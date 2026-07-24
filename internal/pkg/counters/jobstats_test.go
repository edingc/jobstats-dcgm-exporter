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

package counters

import (
	"testing"

	"github.com/NVIDIA/go-dcgm/pkg/dcgm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/NVIDIA/dcgm-exporter/internal/pkg/appconfig"
)

// Jobstats: six-field records declare a legacy alias metric (name, help, multiplier).
func TestExtractCounters_JobstatsAliasRecords(t *testing.T) {
	tests := []struct {
		name    string
		records [][]string
		want    *CounterSet
		wantErr string
	}{
		{
			name: "six-field DCGM record parses alias fields",
			records: [][]string{
				{
					"DCGM_FI_DEV_FB_USED", "gauge", "Framebuffer memory used (in MiB).",
					"nvidia_gpu_memory_used_bytes", "Memory used by the GPU device in bytes", "1048576",
				},
			},
			want: &CounterSet{DCGMCounters: CounterList{{
				FieldID:        dcgm.DCGM_FI_DEV_FB_USED,
				FieldName:      "DCGM_FI_DEV_FB_USED",
				PromType:       "gauge",
				Help:           "Framebuffer memory used (in MiB).",
				AlterFieldName: "nvidia_gpu_memory_used_bytes",
				AlterHelp:      "Memory used by the GPU device in bytes",
				Multiplier:     1048576,
			}}},
		},
		{
			name: "six-field record trims whitespace and accepts multiplier 1",
			records: [][]string{
				{
					"DCGM_FI_DEV_GPU_TEMP", " gauge ", " GPU temperature (in C). ",
					" nvidia_gpu_temperature_celsius ", " Temperature of the GPU device in celsius ", " 1 ",
				},
			},
			want: &CounterSet{DCGMCounters: CounterList{{
				FieldID:        dcgm.DCGM_FI_DEV_GPU_TEMP,
				FieldName:      "DCGM_FI_DEV_GPU_TEMP",
				PromType:       "gauge",
				Help:           "GPU temperature (in C).",
				AlterFieldName: "nvidia_gpu_temperature_celsius",
				AlterHelp:      "Temperature of the GPU device in celsius",
				Multiplier:     1,
			}}},
		},
		{
			name: "six-field exporter record parses alias fields",
			records: [][]string{
				{
					"DCGM_EXP_XID_ERRORS_COUNT", "gauge", "xid count",
					"nvidia_gpu_xid_errors", "XID errors on the GPU device", "1",
				},
			},
			want: &CounterSet{ExporterCounters: CounterList{{
				FieldID:        dcgm.Short(DCGMXIDErrorsCount),
				FieldName:      "DCGM_EXP_XID_ERRORS_COUNT",
				PromType:       "gauge",
				Help:           "xid count",
				AlterFieldName: "nvidia_gpu_xid_errors",
				AlterHelp:      "XID errors on the GPU device",
				Multiplier:     1,
			}}},
		},
		{
			name: "non-integer multiplier is rejected",
			records: [][]string{
				{"DCGM_FI_DEV_FB_USED", "gauge", "fb used", "nvidia_gpu_memory_used_bytes", "bytes", "many"},
			},
			wantErr: "6th field must be a positive integer multiplier",
		},
		{
			name: "zero multiplier is rejected",
			records: [][]string{
				{"DCGM_FI_DEV_FB_USED", "gauge", "fb used", "nvidia_gpu_memory_used_bytes", "bytes", "0"},
			},
			wantErr: "6th field must be a positive integer multiplier",
		},
		{
			name: "four-field record is still malformed",
			records: [][]string{
				{"DCGM_FI_DEV_FB_USED", "gauge", "fb used", "nvidia_gpu_memory_used_bytes"},
			},
			wantErr: "malformed CSV record",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ExtractCounters(tt.records, &appconfig.Config{CollectDCP: false})
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}
}
