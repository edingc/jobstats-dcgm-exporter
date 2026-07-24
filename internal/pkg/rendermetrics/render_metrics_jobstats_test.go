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
	"bytes"
	"strings"
	"testing"

	"github.com/NVIDIA/go-dcgm/pkg/dcgm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/NVIDIA/dcgm-exporter/internal/pkg/collector"
	"github.com/NVIDIA/dcgm-exporter/internal/pkg/counters"
)

func jobstatsTestCounter() counters.Counter {
	return counters.Counter{
		FieldID:        2000,
		FieldName:      "TEST_METRIC",
		PromType:       "gauge",
		AlterFieldName: "nvidia_gpu_test",
		AlterHelp:      "legacy test metric",
		Multiplier:     1000,
	}
}

// Jobstats: alias families, MIG UUID substitution, and the Slurm job identity
// families rendered from HPC-mapper-annotated GPU samples.
func TestRenderJobstatsFamilies(t *testing.T) {
	counter := jobstatsTestCounter()
	metrics := collector.MetricsByCounter{
		counter: []collector.Metric{
			{
				GPU:          "0",
				GPUDevice:    "nvidia0",
				GPUModelName: "Test GPU Model",
				Hostname:     "testhost",
				UUID:         "UUID",
				GPUUUID:      "GPU-uuid-0",
				Counter:      counter,
				Value:        "42",
				AlterValue:   "42000",
				AlterUUID:    "GPU-uuid-0",
				Attributes:   map[string]string{"jobid": "1001", "userid": "500"},
			},
			{
				GPU:           "1",
				GPUDevice:     "nvidia1",
				GPUModelName:  "Test GPU Model",
				Hostname:      "testhost",
				UUID:          "UUID",
				GPUUUID:       "GPU-uuid-1",
				GPUInstanceID: "3",
				MigProfile:    "1g.10gb",
				Counter:       counter,
				Value:         "7",
				AlterValue:    "7000",
				AlterUUID:     "MIG-uuid-1-3",
				Attributes:    map[string]string{"jobid": "2002"},
			},
		},
	}

	w := &bytes.Buffer{}
	require.NoError(t, RenderGroup(w, dcgm.FE_GPU, metrics))
	got := w.String()

	// Main family keeps the stock label set, with the MIG device UUID
	// substituted for MIG samples.
	assert.Contains(t, got, `TEST_METRIC{gpu="0",UUID="GPU-uuid-0",pci_bus_id="",device="nvidia0",`+
		`modelName="Test GPU Model",hostname="testhost",jobid="1001",userid="500"} 42`)
	assert.Contains(t, got, `TEST_METRIC{gpu="1",UUID="MIG-uuid-1-3",pci_bus_id="",device="nvidia1",`+
		`modelName="Test GPU Model",GPU_I_PROFILE="1g.10gb",GPU_I_ID="3",hostname="testhost",jobid="2002"} 7`)

	// Alias family uses the legacy label names and the multiplied value.
	assert.Contains(t, got, "# HELP nvidia_gpu_test legacy test metric\n")
	assert.Contains(t, got, "# TYPE nvidia_gpu_test gauge\n")
	assert.Contains(t, got, `nvidia_gpu_test{minor_number="0",uuid="GPU-uuid-0",device="nvidia0",`+
		`modelName="Test GPU Model",Hostname="testhost",jobid="1001",userid="500"} 42000`)
	assert.Contains(t, got, `nvidia_gpu_test{minor_number="1",uuid="MIG-uuid-1-3",device="nvidia1",`+
		`modelName="Test GPU Model",GPU_I_PROFILE="1g.10gb",GPU_I_ID="3",Hostname="testhost",jobid="2002"} 7000`)

	// Slurm job identity families carry the device identity (GPU_I_* always
	// present) plus jobid/userid labels and report the ids as values.
	assert.Contains(t, got, "# HELP nvidia_gpu_jobId "+slurmJobIDHelp+"\n")
	assert.Contains(t, got, `nvidia_gpu_jobId{minor_number="0",uuid="GPU-uuid-0",device="nvidia0",`+
		`modelName="Test GPU Model",GPU_I_PROFILE="",GPU_I_ID="",Hostname="testhost",jobid="1001",userid="500"} 1001`)
	assert.Contains(t, got, `nvidia_gpu_jobId{minor_number="1",uuid="MIG-uuid-1-3",device="nvidia1",`+
		`modelName="Test GPU Model",GPU_I_PROFILE="1g.10gb",GPU_I_ID="3",Hostname="testhost",jobid="2002"} 2002`)

	assert.Contains(t, got, "# HELP nvidia_gpu_jobUid "+slurmJobUIDHelp+"\n")
	assert.Contains(t, got, `nvidia_gpu_jobUid{minor_number="0",uuid="GPU-uuid-0",device="nvidia0",`+
		`modelName="Test GPU Model",GPU_I_PROFILE="",GPU_I_ID="",Hostname="testhost",jobid="1001",userid="500"} 500`)
	assert.Equal(t, 1, strings.Count(got, "nvidia_gpu_jobUid{"),
		"only the sample with a userid feeds nvidia_gpu_jobUid")
}

// Jobstats: without HPC mapper annotations the output must match stock
// dcgm-exporter, even for counters configured with an alias.
func TestRenderJobstatsWithoutAnnotations(t *testing.T) {
	counter := jobstatsTestCounter()
	metrics := collector.MetricsByCounter{
		counter: []collector.Metric{{
			GPU:          "0",
			GPUDevice:    "nvidia0",
			GPUModelName: "Test GPU Model",
			Hostname:     "testhost",
			UUID:         "UUID",
			GPUUUID:      "GPU-uuid-0",
			Counter:      counter,
			Value:        "42",
			Attributes:   map[string]string{},
		}},
	}

	w := &bytes.Buffer{}
	require.NoError(t, RenderGroup(w, dcgm.FE_GPU, metrics))
	got := w.String()

	assert.Equal(t, "# HELP TEST_METRIC \n"+
		"# TYPE TEST_METRIC gauge\n"+
		`TEST_METRIC{gpu="0",UUID="GPU-uuid-0",pci_bus_id="",device="nvidia0",`+
		`modelName="Test GPU Model",hostname="testhost"} 42`+"\n", got)
}

// Jobstats: one job identity sample per device, first job wins, across all
// counters of the group.
func TestRenderJobstatsDeduplicatesJobSamples(t *testing.T) {
	counterA := counters.Counter{FieldID: 2000, FieldName: "A_METRIC", PromType: "gauge"}
	counterB := counters.Counter{FieldID: 2001, FieldName: "B_METRIC", PromType: "gauge"}

	sample := func(counter counters.Counter, value string, jobID string) collector.Metric {
		return collector.Metric{
			GPU:          "0",
			GPUDevice:    "nvidia0",
			GPUModelName: "Test GPU Model",
			Hostname:     "testhost",
			UUID:         "UUID",
			GPUUUID:      "GPU-uuid-0",
			AlterUUID:    "GPU-uuid-0",
			Counter:      counter,
			Value:        value,
			AlterValue:   value,
			Attributes:   map[string]string{"jobid": jobID},
		}
	}

	metrics := collector.MetricsByCounter{
		counterA: []collector.Metric{sample(counterA, "1", "1001"), sample(counterA, "1", "2002")},
		counterB: []collector.Metric{sample(counterB, "2", "1001"), sample(counterB, "2", "2002")},
	}

	w := &bytes.Buffer{}
	require.NoError(t, RenderGroup(w, dcgm.FE_GPU, metrics))
	got := w.String()

	require.Equal(t, 1, strings.Count(got, "nvidia_gpu_jobId{"))
	assert.Contains(t, got, `jobid="1001"} 1001`)
}

// Jobstats: a non-numeric job id cannot be rendered as a sample value; it is
// skipped instead of failing the scrape.
func TestRenderJobstatsSkipsNonNumericJobID(t *testing.T) {
	counter := counters.Counter{FieldID: 2000, FieldName: "TEST_METRIC", PromType: "gauge"}
	metrics := collector.MetricsByCounter{
		counter: []collector.Metric{{
			GPU:          "0",
			GPUDevice:    "nvidia0",
			GPUModelName: "Test GPU Model",
			UUID:         "UUID",
			GPUUUID:      "GPU-uuid-0",
			AlterUUID:    "GPU-uuid-0",
			Counter:      counter,
			Value:        "42",
			AlterValue:   "42",
			Attributes:   map[string]string{"jobid": "job1-0"},
		}},
	}

	w := &bytes.Buffer{}
	require.NoError(t, RenderGroup(w, dcgm.FE_GPU, metrics))

	assert.NotContains(t, w.String(), "nvidia_gpu_jobId{")
}
