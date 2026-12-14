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
	"cmp"
	stdos "os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/NVIDIA/go-dcgm/pkg/dcgm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"

	"github.com/NVIDIA/dcgm-exporter/internal/pkg/collector"
	"github.com/NVIDIA/dcgm-exporter/internal/pkg/counters"
	"github.com/NVIDIA/dcgm-exporter/internal/pkg/deviceinfo"
	"github.com/NVIDIA/dcgm-exporter/internal/pkg/testutils"
)

const (
	testGPU0UUID = "GPU-8b4054a4-c830-20d4-1111-222222222222"
	testGPU1UUID = "GPU-d6dd33b9-e50e-997c-f303-c8f7312fa498"
	testGPU2UUID = "GPU-0a0b0c0d-0000-1111-2222-333333333333"
	testMIGUUID  = "MIG-2201f4b1-a001-5ae1-87df-c6ef1d8adfab"
)

// writeMappingFiles writes each name/content pair into dir as a job mapping file.
func writeMappingFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()

	for name, content := range files {
		require.NoError(t, stdos.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
	}
}

// Jobstats: mapping files may carry "jobid userid" lines, be named by device
// UUID, and the mapper computes alias values/UUIDs for the legacy metrics.
func TestHPCProcessJobstats(t *testing.T) {
	ctrl := gomock.NewController(t)
	mappingDir := t.TempDir()
	writeMappingFiles(t, mappingDir, map[string]string{
		"0":          "1001 500\n",
		testGPU1UUID: "2002\n",
		"1":          "9999\n",
		testMIGUUID:  "3003 600\n",
		"2":          "1 2 3\n4004 700\n",
	})

	sysInfo := testutils.MockGPUDeviceInfo(ctrl, 4, map[int][]deviceinfo.GPUInstanceInfo{
		3: {{
			EntityId: 7,
			Info:     dcgm.MigEntityInfo{NvmlInstanceId: 0},
			UUID:     testMIGUUID,
		}},
	})

	counter := counters.Counter{
		FieldID:        1001,
		FieldName:      "DCGM_FI_DEV_FB_USED",
		PromType:       "gauge",
		AlterFieldName: "nvidia_gpu_memory_used_bytes",
		AlterHelp:      "Memory used by the GPU device in bytes",
		Multiplier:     1000,
	}
	metrics := collector.MetricsByCounter{
		counter: []collector.Metric{
			{
				GPU: "0", GPUUUID: testGPU0UUID, Value: "25",
				Counter: counter, Attributes: map[string]string{},
			},
			{
				GPU: "1", GPUUUID: testGPU1UUID, Value: "0.5",
				Counter: counter, Attributes: map[string]string{},
			},
			{
				GPU: "2", GPUUUID: testGPU2UUID, Value: "3",
				Counter: counter, Attributes: map[string]string{},
			},
			{
				GPU: "3", GPUUUID: testGPU1UUID, GPUInstanceID: "0", MigProfile: "1g.10gb", Value: "7",
				Counter: counter, Attributes: map[string]string{},
			},
		},
	}

	mapper := newHPCMapper(hpcTestConfig(mappingDir))
	require.NoError(t, mapper.Process(metrics, sysInfo))

	metricValues := metrics[counter]
	require.Len(t, metricValues, 4)
	slices.SortFunc(metricValues, func(a, b collector.Metric) int {
		return cmp.Compare(a.GPU, b.GPU)
	})

	// GPU 0 matched by <GPU_ID> file with a "jobid userid" line.
	assert.Equal(t, "1001", metricValues[0].Attributes[HpcJobAttribute])
	assert.Equal(t, "500", metricValues[0].Attributes[HpcUserAttribute])
	assert.Equal(t, "25000", metricValues[0].AlterValue)
	assert.Equal(t, testGPU0UUID, metricValues[0].AlterUUID)

	// GPU 1 matched by a GPU-<uuid> named file, which takes priority over the
	// <GPU_ID> file, with a jobid-only line.
	assert.Equal(t, "2002", metricValues[1].Attributes[HpcJobAttribute])
	assert.NotContains(t, metricValues[1].Attributes, HpcUserAttribute)
	assert.Equal(t, "500", metricValues[1].AlterValue)
	assert.Equal(t, testGPU1UUID, metricValues[1].AlterUUID)

	// GPU 2 skips a malformed line with more than a job and a user ID.
	assert.Equal(t, "4004", metricValues[2].Attributes[HpcJobAttribute])
	assert.Equal(t, "700", metricValues[2].Attributes[HpcUserAttribute])
	assert.Equal(t, "3000", metricValues[2].AlterValue)

	// GPU 3 MIG instance matched by its MIG-<uuid> named file.
	assert.Equal(t, "3003", metricValues[3].Attributes[HpcJobAttribute])
	assert.Equal(t, "600", metricValues[3].Attributes[HpcUserAttribute])
	assert.Equal(t, "7000", metricValues[3].AlterValue)
	assert.Equal(t, testMIGUUID, metricValues[3].AlterUUID)
}

func TestFindMIGUUID(t *testing.T) {
	ctrl := gomock.NewController(t)
	sysInfo := testutils.MockGPUDeviceInfo(ctrl, 2, map[int][]deviceinfo.GPUInstanceInfo{
		1: {{
			EntityId: 3,
			Info:     dcgm.MigEntityInfo{NvmlInstanceId: 5},
			UUID:     testMIGUUID,
		}},
	})

	assert.Equal(t, testMIGUUID, FindMIGUUID(sysInfo, "1", "5"))
	assert.Empty(t, FindMIGUUID(sysInfo, "1", "6"), "unknown instance id")
	assert.Empty(t, FindMIGUUID(sysInfo, "7", "5"), "GPU id out of range")
	assert.Empty(t, FindMIGUUID(sysInfo, "x", "5"), "non-numeric GPU id")
	assert.Empty(t, FindMIGUUID(sysInfo, "1", "x"), "non-numeric instance id")
	assert.Empty(t, FindMIGUUID(nil, "1", "5"), "nil system info")
}
