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

package deviceinfo

import (
	"testing"

	"github.com/NVIDIA/go-dcgm/pkg/dcgm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func stubMIGDeviceListing(t *testing.T, output string, err error) {
	t.Helper()

	original := migDeviceListing
	migDeviceListing = func() ([]byte, error) { return []byte(output), err }
	t.Cleanup(func() { migDeviceListing = original })
}

func migTestInfo() *Info {
	info := &Info{gpuCount: 2}
	info.gpus[0].DeviceInfo = dcgm.Device{GPU: 0, UUID: "GPU-d6dd33b9-e50e-997c-f303-c8f7312fa498"}
	info.gpus[0].MigEnabled = true
	info.gpus[0].GPUInstances = []GPUInstanceInfo{
		{EntityId: 0, Info: dcgm.MigEntityInfo{NvmlInstanceId: 3}},
		{EntityId: 1, Info: dcgm.MigEntityInfo{NvmlInstanceId: 5}},
	}
	info.gpus[1].DeviceInfo = dcgm.Device{GPU: 1, UUID: "GPU-8b4054a4-c830-20d4-1111-222222222222"}

	return info
}

func TestCollectMIGUUIDs(t *testing.T) {
	info := migTestInfo()
	stubMIGDeviceListing(t, "GPU 0: NVIDIA A100 80GB PCIe (UUID: GPU-d6dd33b9-e50e-997c-f303-c8f7312fa498)\n"+
		"  MIG 1g.10gb     Device  0: (UUID: MIG-da198618-61fd-5018-bc74-f324c3259dbf)\n"+
		"  MIG 1g.10gb     Device  1: (UUID: MIG-2201f4b1-a001-5ae1-87df-c6ef1d8adfab)\n"+
		"GPU 1: NVIDIA A100 80GB PCIe (UUID: GPU-8b4054a4-c830-20d4-1111-222222222222)\n", nil)

	require.NoError(t, info.collectMIGUUIDs())

	assert.Equal(t, "MIG-da198618-61fd-5018-bc74-f324c3259dbf", info.gpus[0].GPUInstances[0].UUID)
	assert.Equal(t, "MIG-2201f4b1-a001-5ae1-87df-c6ef1d8adfab", info.gpus[0].GPUInstances[1].UUID)
}

func TestCollectMIGUUIDsErrors(t *testing.T) {
	tests := []struct {
		name    string
		listing string
		wantErr string
	}{
		{
			name:    "unknown GPU UUID",
			listing: "GPU 0: NVIDIA A100 80GB PCIe (UUID: GPU-not-a-known-uuid)\n",
			wantErr: "failed to find GPU",
		},
		{
			name:    "MIG device without preceding GPU",
			listing: "  MIG 1g.10gb     Device  0: (UUID: MIG-da198618-61fd-5018-bc74-f324c3259dbf)\n",
			wantErr: "no previous GPU",
		},
		{
			name: "MIG device index out of range",
			listing: "GPU 0: NVIDIA A100 80GB PCIe (UUID: GPU-d6dd33b9-e50e-997c-f303-c8f7312fa498)\n" +
				"  MIG 1g.10gb     Device  2: (UUID: MIG-da198618-61fd-5018-bc74-f324c3259dbf)\n",
			wantErr: "only has 2 MIG instances",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := migTestInfo()
			stubMIGDeviceListing(t, tt.listing, nil)

			err := info.collectMIGUUIDs()

			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestHasMIGInstances(t *testing.T) {
	assert.True(t, migTestInfo().hasMIGInstances())

	noMIG := &Info{gpuCount: 1}
	noMIG.gpus[0].DeviceInfo = dcgm.Device{GPU: 0, UUID: "GPU-d6dd33b9-e50e-997c-f303-c8f7312fa498"}
	assert.False(t, noMIG.hasMIGInstances())
}
