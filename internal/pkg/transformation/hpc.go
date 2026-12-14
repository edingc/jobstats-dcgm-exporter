/*
 * Copyright (c) 2024, NVIDIA CORPORATION.  All rights reserved.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package transformation

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/NVIDIA/go-dcgm/pkg/dcgm"

	"github.com/NVIDIA/dcgm-exporter/internal/pkg/appconfig"
	"github.com/NVIDIA/dcgm-exporter/internal/pkg/collector"
	"github.com/NVIDIA/dcgm-exporter/internal/pkg/deviceinfo"
	"github.com/NVIDIA/dcgm-exporter/internal/pkg/logging"
)

// hpcMapper copies GPU samples for jobs named by files in the configured directory.
type hpcMapper struct {
	Config              *appconfig.Config
	unavailableWarnings warningLimiter
}

// newHPCMapper creates the mapper. A directory that is missing or unreadable
// is not an error: Process checks it on every scrape, warns at most every few
// minutes, and uses the directory once it can be read.
func newHPCMapper(c *appconfig.Config) *hpcMapper {
	slog.Info(fmt.Sprintf("HPC job mapping is enabled and watch for the %q directory", c.HPCJobMappingDir))
	return &hpcMapper{Config: c}
}

// Name identifies the HPC transform in logs and tests.
func (p *hpcMapper) Name() string {
	return "hpcMapper"
}

// warnUnavailable logs that the mapping directory or one of its files cannot be
// read, at most once per interval, because the failure repeats on every scrape.
func (p *hpcMapper) warnUnavailable(location string, err error) {
	if !p.unavailableWarnings.allowFor(location) {
		return
	}

	slog.Warn(fmt.Sprintf("HPC job mapping '%s' is not usable; job labels are missing for it until it is. "+
		"The exporter keeps checking.", location), slog.String(logging.ErrorKey, err.Error()))
}

// Process copies samples per mapped job and keeps samples without a job mapping.
// Jobstats: it also sets each sample's alias value and device UUID, and prefers
// a mapping file named by device UUID over one named by GPU index.
func (p *hpcMapper) Process(metrics collector.MetricsByCounter, sysInfo deviceinfo.Provider) error {
	// Jobstats: resolve device UUIDs first so UUID-named mapping files are read.
	uuids := jobstatsDeviceUUIDs(metrics, sysInfo)

	gpuToJobMap, ok := p.readJobMapping(metrics, uuids)
	if !ok {
		return nil
	}

	for counter := range metrics {
		var modifiedMetrics []collector.Metric

		for _, metric := range metrics[counter] {
			key := hpcJobMapKey(metric)
			metric.AlterValue = jobstatsAliasValue(metric)
			metric.AlterUUID = uuids[key]

			jobs := gpuToJobMap[key]
			if uuidJobs, uuidExists := gpuToJobMap[metric.AlterUUID]; uuidExists {
				jobs = uuidJobs
			}
			if len(jobs) == 0 {
				modifiedMetrics = append(modifiedMetrics, metric)
				continue
			}

			for _, job := range jobs {
				// Jobstats: a mapping line holds a job ID and at most one user ID.
				if len(strings.Fields(job)) > 2 {
					slog.Error(fmt.Sprintf("Invalid job+user %q for GPU %s", job, metric.GPU))
					continue
				}
				modifiedMetrics = append(modifiedMetrics, metricWithHPCJob(metric, job))
			}
		}

		metrics[counter] = modifiedMetrics
	}

	return nil
}

// readJobMapping opens the directory once and reads only the files named after
// the GPUs and MIG instances in metrics, and (Jobstats) after their device
// UUIDs. It reports false, after a rate-limited warning, when the directory
// cannot be opened, so the scrape goes on without job labels. A missing file or
// a directory is skipped quietly; an unsafe or invalid file warns and only
// leaves its own GPU without labels. A UUID-named file is in the result only
// when it was read, so its presence can take priority over the index file.
func (p *hpcMapper) readJobMapping(metrics collector.MetricsByCounter, uuids map[string]string) (map[string][]string, bool) {
	dir := p.Config.HPCJobMappingDir

	directory, err := openMappingDirectory(dir)
	if err != nil {
		p.warnUnavailable(dir, err)
		return nil, false
	}
	defer directory.Close()

	gpuToJobMap := make(map[string][]string)
	for _, samples := range metrics {
		for _, metric := range samples {
			name := hpcJobMapKey(metric)
			if _, seen := gpuToJobMap[name]; seen || !validGPUFile.MatchString(name) {
				continue
			}

			jobs, err := readMappingAt(directory, name, p.Config)
			gpuToJobMap[name] = jobs

			if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, errMappingIsDirectory) {
				p.warnUnavailable(path.Join(dir, name), err)
			}
		}
	}

	// Jobstats: read UUID-named files, keeping only those that were read.
	for _, uuid := range uuids {
		if _, seen := gpuToJobMap[uuid]; seen || !validGPUFile.MatchString(uuid) {
			continue
		}

		jobs, err := readMappingAt(directory, uuid, p.Config)
		if err != nil {
			if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, errMappingIsDirectory) {
				p.warnUnavailable(path.Join(dir, uuid), err)
			}
			continue
		}
		gpuToJobMap[uuid] = jobs
	}

	return gpuToJobMap, true
}

// jobstatsDeviceUUIDs maps each job file key in metrics to its device UUID:
// the MIG device UUID for a MIG sample, the GPU UUID otherwise. A MIG instance
// whose UUID cannot be resolved maps to "".
func jobstatsDeviceUUIDs(metrics collector.MetricsByCounter, sysInfo deviceinfo.Provider) map[string]string {
	uuids := make(map[string]string)
	for _, samples := range metrics {
		for _, metric := range samples {
			key := hpcJobMapKey(metric)
			if _, seen := uuids[key]; seen {
				continue
			}

			if metric.MigProfile != "" {
				uuids[key] = FindMIGUUID(sysInfo, metric.GPU, metric.GPUInstanceID)
			} else {
				uuids[key] = metric.GPUUUID
			}
		}
	}

	return uuids
}

// jobstatsAliasValue returns the sample value scaled by the counter's alias
// multiplier. A value that does not parse as a number is returned unchanged.
func jobstatsAliasValue(metric collector.Metric) string {
	if metric.Counter.Multiplier <= 1 {
		return metric.Value
	}

	value, err := strconv.ParseFloat(metric.Value, 64)
	if err != nil {
		return metric.Value
	}

	return strconv.FormatFloat(value*float64(metric.Counter.Multiplier), 'f', -1, 64)
}

// FindMIGUUID returns the MIG device UUID (MIG-<uuid>) for the given GPU's MIG
// instance, or "" when the instance cannot be resolved.
func FindMIGUUID(sysInfo deviceinfo.Provider, gpu string, instanceID string) string {
	if sysInfo == nil {
		return ""
	}

	gpuID, err := strconv.ParseUint(gpu, 10, 32)
	if err != nil {
		slog.Error(fmt.Sprintf("Got metric with GPU id %s that is not a positive integer", gpu))
		return ""
	}
	if uint(gpuID) >= sysInfo.GPUCount() {
		slog.Error(fmt.Sprintf("Got metric with GPU id %s which is bigger than the number of GPUs %d",
			gpu, sysInfo.GPUCount()))
		return ""
	}

	migID, err := strconv.ParseUint(instanceID, 10, 32)
	if err != nil {
		slog.Error(fmt.Sprintf("Got metric for GPU #%s and MIG instance id %s that is not a positive integer",
			gpu, instanceID))
		return ""
	}

	for _, instance := range sysInfo.GPUs()[gpuID].GPUInstances {
		if instance.Info.NvmlInstanceId == uint(migID) {
			return instance.UUID
		}
	}

	slog.Warn(fmt.Sprintf("Got metric for GPU #%s and MIG instance id %s that is not in the system info",
		gpu, instanceID))
	return ""
}

// hpcJobMapKey is the job file name that applies to a metric: the GPU, or the
// GPU and instance for a MIG sample.
func hpcJobMapKey(metric collector.Metric) string {
	if metric.MigProfile != "" {
		return fmt.Sprintf("%s.%s", metric.GPU, metric.GPUInstanceID)
	}
	return metric.GPU
}

// metricWithHPCJob copies a sample and labels the copy with one job.
// Jobstats: a mapping line is either "jobid" or "jobid userid"; the second form
// also sets the userid attribute.
func metricWithHPCJob(metric collector.Metric, job string) collector.Metric {
	modified := cloneMetric(metric)
	if modified.Attributes == nil {
		slog.Debug("modifiedMetric.Attributes is nil, making an empty map")
		modified.Attributes = make(map[string]string)
	}
	preserveHPCJobPodLabel(&modified)

	fields := strings.Fields(job)
	modified.Attributes[hpcJobAttribute] = fields[0]
	if len(fields) == 2 {
		modified.Attributes[HpcUserAttribute] = fields[1]
	}
	return modified
}

// preserveHPCJobPodLabel renames a Kubernetes pod label that would collide
// with the scheduler-owned hpc_job attribute added by this transform. FE_GPU
// is intentional: the generated pod_label_hpc_job[_conflictN] names do not
// overlap static built-ins of any supported group, and GPU rules also protect
// the configurable UUID label. Revisit the group if the fallback base changes.
func preserveHPCJobPodLabel(metric *collector.Metric) {
	value, exists := metric.Labels[hpcJobAttribute]
	if !exists {
		return
	}

	delete(metric.Labels, hpcJobAttribute)
	metric.Labels[availablePodLabelName(*metric, dcgm.FE_GPU, hpcJobAttribute)] = value
}

// validGPUFile matches Slurm job mapping filenames: plain GPU IDs (e.g. "0", "1"),
// MIG instance IDs in <GPU_ID>.<GPU_INSTANCE_ID> format (e.g. "2.0", "3.10"), or
// (Jobstats) device UUIDs (e.g. "GPU-8b4054a4-...", "MIG-2201f4b1-...").
var validGPUFile = regexp.MustCompile(`^(\d+(\.\d+)?|(GPU|MIG)-[0-9a-fA-F-]+)$`)
