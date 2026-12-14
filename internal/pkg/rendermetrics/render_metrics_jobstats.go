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

package rendermetrics

import (
	"fmt"
	"log/slog"

	dto "github.com/prometheus/client_model/go"
	"github.com/prometheus/common/model"

	"github.com/NVIDIA/dcgm-exporter/internal/pkg/collector"
	"github.com/NVIDIA/dcgm-exporter/internal/pkg/counters"
)

// Jobstats: legacy metrics compatible with Princeton's nvidia_gpu_prometheus_exporter.
//
// A counter configured with an alias (three extra CSV fields) renders a second
// metric family under the alias name with the legacy label set, and GPU samples
// annotated with Slurm job identity additionally feed the nvidia_gpu_jobId /
// nvidia_gpu_jobUid families.

const (
	slurmJobIDFamily  = "nvidia_gpu_jobId"
	slurmJobIDHelp    = "JobId number of a job currently using this GPU as reported by Slurm"
	slurmJobUIDFamily = "nvidia_gpu_jobUid"
	slurmJobUIDHelp   = "Uid number of user running jobs on this GPU"
)

// jobstatsUUID returns the device UUID reported for a GPU sample: the MIG
// device UUID when the HPC mapper resolved one, the GPU UUID otherwise.
func jobstatsUUID(metric collector.Metric) string {
	if metric.AlterUUID != "" {
		return metric.AlterUUID
	}

	return metric.GPUUUID
}

// addAliasCounterMetrics renders a counter's alias family from the alias values
// computed by the HPC mapper. Samples without an alias value are skipped, and
// the family is omitted entirely when no sample carries one.
func addAliasCounterMetrics(
	builders map[string]*metricFamilyBuilder,
	counter counters.Counter,
	metrics []collector.Metric,
) error {
	aliased := make([]collector.Metric, 0, len(metrics))
	for _, metric := range metrics {
		if metric.AlterValue != "" {
			aliased = append(aliased, metric)
		}
	}
	if len(aliased) == 0 {
		return nil
	}

	aliasCounter := counters.Counter{
		FieldName: counter.AlterFieldName,
		PromType:  counter.PromType,
		Help:      counter.AlterHelp,
	}

	metricType, err := metricTypeForCounter(aliasCounter)
	if err != nil {
		return err
	}

	if !model.LegacyValidation.IsValidMetricName(aliasCounter.FieldName) {
		return fmt.Errorf("invalid Prometheus metric name %q", aliasCounter.FieldName)
	}

	builder, err := metricFamilyBuilderFor(builders, aliasCounter, metricType, len(aliased))
	if err != nil {
		return err
	}

	for _, metric := range aliased {
		value, err := parseMetricValue(aliasCounter, metric.AlterValue)
		if err != nil {
			return err
		}

		labels, err := aliasMetricLabels(metric)
		if err != nil {
			return fmt.Errorf("metric family %q: %w", aliasCounter.FieldName, err)
		}

		if err := appendScalarSample(builder, aliasCounter.FieldName, metricType, value, labels); err != nil {
			return err
		}
	}

	return nil
}

// aliasMetricLabels builds the legacy label set used by alias metric families.
func aliasMetricLabels(metric collector.Metric) ([]*dto.LabelPair, error) {
	builder := newLabelPairs()

	if err := builder.add("minor_number", metric.GPU); err != nil {
		return nil, err
	}

	if err := builder.add("uuid", jobstatsUUID(metric)); err != nil {
		return nil, err
	}

	if err := builder.add("device", metric.GPUDevice); err != nil {
		return nil, err
	}

	if err := builder.add("modelName", metric.GPUModelName); err != nil {
		return nil, err
	}

	if metric.MigProfile != "" {
		if err := builder.add("GPU_I_PROFILE", metric.MigProfile); err != nil {
			return nil, err
		}

		if err := builder.add("GPU_I_ID", metric.GPUInstanceID); err != nil {
			return nil, err
		}
	}

	if metric.Hostname != "" {
		if err := builder.add("Hostname", metric.Hostname); err != nil {
			return nil, err
		}
	}

	if err := builder.addMap(metric.Labels); err != nil {
		return nil, err
	}

	if err := builder.addMap(metric.Attributes); err != nil {
		return nil, err
	}

	return builder.labels, nil
}

// addSlurmJobFamilies renders one nvidia_gpu_jobId sample (and, when a user id
// is known, one nvidia_gpu_jobUid sample) per GPU or MIG device that carries a
// Slurm job identity. Only the first job seen per device is reported.
func addSlurmJobFamilies(
	builders map[string]*metricFamilyBuilder,
	countersForGroup []counters.Counter,
	metrics collector.MetricsByCounter,
) error {
	seenDevices := map[string]struct{}{}

	for _, counter := range countersForGroup {
		for _, metric := range metrics[counter] {
			jobID := metric.Attributes[collector.JobstatsJobAttribute]
			if jobID == "" {
				continue
			}

			identity, err := slurmDeviceLabels(metric)
			if err != nil {
				return fmt.Errorf("metric family %q: %w", slurmJobIDFamily, err)
			}

			deviceKey := labelSignature(identity.labels)
			if _, seen := seenDevices[deviceKey]; seen {
				continue
			}
			seenDevices[deviceKey] = struct{}{}

			jobValue, err := parseMetricValue(counters.Counter{FieldName: slurmJobIDFamily, PromType: "gauge"}, jobID)
			if err != nil {
				slog.Warn(fmt.Sprintf("Jobstats: skipping %s sample with non-numeric job id %q", slurmJobIDFamily, jobID))
				continue
			}

			userID := metric.Attributes[collector.JobstatsUserAttribute]
			if err := identity.add("jobid", jobID); err != nil {
				return fmt.Errorf("metric family %q: %w", slurmJobIDFamily, err)
			}
			if userID != "" {
				if err := identity.add("userid", userID); err != nil {
					return fmt.Errorf("metric family %q: %w", slurmJobIDFamily, err)
				}
			}

			builder, err := metricFamilyBuilderFor(builders, counters.Counter{
				FieldName: slurmJobIDFamily,
				PromType:  "gauge",
				Help:      slurmJobIDHelp,
			}, dto.MetricType_GAUGE, 1)
			if err != nil {
				return err
			}
			if err := appendScalarSample(builder, slurmJobIDFamily, dto.MetricType_GAUGE, jobValue, identity.labels); err != nil {
				return err
			}

			if userID == "" {
				continue
			}

			userValue, err := parseMetricValue(counters.Counter{FieldName: slurmJobUIDFamily, PromType: "gauge"}, userID)
			if err != nil {
				slog.Warn(fmt.Sprintf("Jobstats: skipping %s sample with non-numeric user id %q", slurmJobUIDFamily, userID))
				continue
			}

			uidBuilder, err := metricFamilyBuilderFor(builders, counters.Counter{
				FieldName: slurmJobUIDFamily,
				PromType:  "gauge",
				Help:      slurmJobUIDHelp,
			}, dto.MetricType_GAUGE, 1)
			if err != nil {
				return err
			}
			if err := appendScalarSample(uidBuilder, slurmJobUIDFamily, dto.MetricType_GAUGE, userValue, identity.labels); err != nil {
				return err
			}
		}
	}

	return nil
}

// slurmDeviceLabels builds the legacy device identity labels for the Slurm job
// families. GPU_I_PROFILE and GPU_I_ID are always present, matching the legacy
// exporter output.
func slurmDeviceLabels(metric collector.Metric) (*labelPairs, error) {
	builder := newLabelPairs()

	if err := builder.add("minor_number", metric.GPU); err != nil {
		return nil, err
	}

	if err := builder.add("uuid", metric.AlterUUID); err != nil {
		return nil, err
	}

	if err := builder.add("device", metric.GPUDevice); err != nil {
		return nil, err
	}

	if err := builder.add("modelName", metric.GPUModelName); err != nil {
		return nil, err
	}

	if err := builder.add("GPU_I_PROFILE", metric.MigProfile); err != nil {
		return nil, err
	}

	if err := builder.add("GPU_I_ID", metric.GPUInstanceID); err != nil {
		return nil, err
	}

	if metric.Hostname != "" {
		if err := builder.add("Hostname", metric.Hostname); err != nil {
			return nil, err
		}
	}

	return builder, nil
}

// appendScalarSample appends one scalar sample to a family, enforcing the same
// duplicate-label-set invariant as the primary renderer.
func appendScalarSample(
	builder *metricFamilyBuilder,
	familyName string,
	metricType dto.MetricType,
	value float64,
	labels []*dto.LabelPair,
) error {
	dtoMetric := &dto.Metric{Label: labels}

	switch metricType {
	case dto.MetricType_COUNTER:
		dtoMetric.Counter = &dto.Counter{Value: float64Ptr(value)}
	case dto.MetricType_GAUGE:
		dtoMetric.Gauge = &dto.Gauge{Value: float64Ptr(value)}
	case dto.MetricType_UNTYPED:
		dtoMetric.Untyped = &dto.Untyped{Value: float64Ptr(value)}
	default:

		return fmt.Errorf("unsupported rendered metric type %s", metricType)
	}

	signature := labelSignature(labels)
	if _, exists := builder.seen[signature]; exists {
		return fmt.Errorf("metric family %q has duplicate sample labels %s", familyName, signature)
	}

	builder.seen[signature] = struct{}{}
	builder.family.Metric = append(builder.family.Metric, dtoMetric)
	builder.signatures = append(builder.signatures, signature)

	return nil
}
