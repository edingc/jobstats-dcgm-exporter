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
	"fmt"
	"log/slog"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// Jobstats: DCGM does not expose MIG device UUIDs, but Slurm job mapping and the
// legacy alias metrics identify MIG devices by MIG-<uuid>. They are collected
// from `nvidia-smi -L` after the MIG hierarchy has been initialized.

// migDeviceListing returns raw `nvidia-smi -L` output. Variable so tests can
// substitute canned listings.
var migDeviceListing = func() ([]byte, error) {
	return exec.Command("/usr/bin/nvidia-smi", "-L").CombinedOutput()
}

// migDeviceLine matches both device line shapes of `nvidia-smi -L`:
//
//	GPU 0: NVIDIA A100 80GB PCIe (UUID: GPU-d6dd33b9-e50e-997c-f303-c8f7312fa498)
//	  MIG 1g.10gb     Device  0: (UUID: MIG-da198618-61fd-5018-bc74-f324c3259dbf)
var migDeviceLine = regexp.MustCompile(` ([0-9]+):.*(MIG|GPU)-([^)]+)\)`)

// hasMIGInstances reports whether any GPU exposes MIG instances.
func (s *Info) hasMIGInstances() bool {
	for i := uint(0); i < s.gpuCount; i++ {
		if len(s.gpus[i].GPUInstances) > 0 {
			return true
		}
	}

	return false
}

// collectMIGUUIDs parses `nvidia-smi -L` and stores each MIG device UUID on the
// matching GPU instance. MIG devices are listed under their parent GPU, in the
// same order DCGM reports the GPU instances.
func (s *Info) collectMIGUUIDs() error {
	output, err := migDeviceListing()
	if err != nil {
		return err
	}

	currentGPU := -1
	for n, line := range strings.Split(string(output), "\n") {
		result := migDeviceLine.FindStringSubmatch(line)
		if len(result) != 4 {
			if len(line) > 1 {
				slog.Warn(fmt.Sprintf("Unexpectedly formatted output from nvidia-smi, line %d: %s", n, line))
			}
			continue
		}

		deviceID64, _ := strconv.ParseUint(result[1], 10, 32)
		deviceID := int(deviceID64)
		uuid := result[2] + "-" + result[3]

		switch result[2] {
		case "GPU":
			currentGPU = -1
			for i := uint(0); i < s.gpuCount; i++ {
				if s.gpus[i].DeviceInfo.UUID == uuid {
					currentGPU = int(i)
				}
			}
			if currentGPU == -1 {
				return fmt.Errorf("failed to find GPU with id %d and UUID %s", deviceID, uuid)
			}
		case "MIG":
			if currentGPU == -1 {
				return fmt.Errorf("found a MIG device with id %d and UUID %s but no previous GPU", deviceID, uuid)
			}
			if deviceID >= len(s.gpus[currentGPU].GPUInstances) {
				return fmt.Errorf("found a MIG device (%s) with id %d but GPU %d (%s) only has %d MIG instances",
					uuid, deviceID, currentGPU, s.gpus[currentGPU].DeviceInfo.UUID,
					len(s.gpus[currentGPU].GPUInstances))
			}
			s.gpus[currentGPU].GPUInstances[deviceID].UUID = uuid
		}
	}

	s.logMIGInventory()

	return nil
}

// logMIGInventory logs the GPU/MIG identity mapping collected for job mapping.
func (s *Info) logMIGInventory() {
	for i := uint(0); i < s.gpuCount; i++ {
		slog.Info(fmt.Sprintf("GPU #%d, UUID %s", i, s.gpus[i].DeviceInfo.UUID))
		for _, instance := range s.gpus[i].GPUInstances {
			slog.Info(fmt.Sprintf("  MIG InstanceID %d, UUID %s, Profile %s",
				instance.Info.NvmlInstanceId, instance.UUID, instance.ProfileName))
			for _, computeInstance := range instance.ComputeInstances {
				slog.Info(fmt.Sprintf("    computeinstance InstanceID %d, Profile %s",
					computeInstance.EntityId, computeInstance.ProfileName))
			}
		}
	}
}
