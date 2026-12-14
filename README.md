<div align="center">

<img src="assets/logo.svg" alt="DCGM Exporter logo" width="180" />

# DCGM Exporter

**NVIDIA hardware telemetry for Prometheus.**

<a href="https://docs.nvidia.com/datacenter/dcgm/latest/installation/install-dcgm-exporter.html">Get started</a>
·
<a href="https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgm-exporter.html">Command reference</a>
·
<a href="deployment/README.md">Deploy with Helm</a>
·
<a href="CONTRIBUTING.md">Contribute</a>

<p>
  <a href="https://github.com/NVIDIA/dcgm-exporter/actions/workflows/go.yml"><img alt="GitHub Actions build" src="https://github.com/NVIDIA/dcgm-exporter/actions/workflows/go.yml/badge.svg?branch=main" /></a>
  <a href="https://app.codecov.io/gh/NVIDIA/dcgm-exporter"><img alt="Codecov coverage" src="https://img.shields.io/codecov/c/github/NVIDIA/dcgm-exporter/main" /></a>
  <a href="https://github.com/NVIDIA/dcgm-exporter/releases"><img alt="Latest release" src="https://img.shields.io/github/v/release/NVIDIA/dcgm-exporter?display_name=tag&amp;sort=semver" /></a>
  <a href="https://docs.nvidia.com/datacenter/dcgm/latest/installation/install-dcgm-exporter.html"><img alt="NVIDIA documentation" src="https://img.shields.io/badge/docs-NVIDIA-76B900?logo=nvidia&amp;logoColor=white" /></a>
  <a href="https://catalog.ngc.nvidia.com/orgs/nvidia/teams/k8s/containers/dcgm-exporter"><img alt="NGC container image" src="https://img.shields.io/badge/container-NGC-76B900?logo=nvidia&amp;logoColor=white" /></a>
  <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/badge/License-Apache--2.0-blue.svg" /></a>
</p>

</div>

---

## Overview

DCGM Exporter exposes NVIDIA GPU telemetry from [NVIDIA Data Center GPU
Manager (DCGM)](https://developer.nvidia.com/dcgm) in the Prometheus text
format. This repository contains the exporter source, container and package
builds, Helm chart, tests, and a Grafana dashboard.

## Documentation

Use the official NVIDIA documentation for user guidance:

- [Install DCGM Exporter](https://docs.nvidia.com/datacenter/dcgm/latest/installation/install-dcgm-exporter.html)
- [Configure Prometheus for DCGM Exporter](https://docs.nvidia.com/datacenter/dcgm/latest/learn/getting-started-for-system-administrators/configure-prometheus-for-dcgm-exporter.html)
- [`dcgm-exporter` command reference](https://docs.nvidia.com/datacenter/dcgm/latest/reference/command-line-reference/dcgm-exporter.html)
- [DCGM Exporter Metrics](https://docs.nvidia.com/datacenter/dcgm/latest/reference/dcgm-exporter-metrics.html)
- [DCGM Exporter Release Notes](https://docs.nvidia.com/datacenter/dcgm/latest/release-notes/dcgm-exporter.html)

The installation guide covers deployment, configuration, verification,
administration, and troubleshooting.

## Version compatibility

Run DCGM Exporter with the DCGM version paired with that exporter release.
See [Version Compatibility](https://docs.nvidia.com/datacenter/dcgm/latest/installation/install-dcgm-exporter.html#dcgm-exporter-version-compatibility)
for supported package and remote-connection combinations.

## Repository resources

- [Helm chart configuration and troubleshooting](deployment/README.md)
- [Contribution requirements and development workflow](CONTRIBUTING.md)
- [Kubernetes integration and end-to-end tests](tests/k8s/README.md)
- [Container tests and image examples](tests/container/README.md)
- [CLI package maintainer note](pkg/cmd/README.md)
- [Default metric definitions](etc/default-counters.csv)

## Dashboards

- Checked-in Grafana dashboard: [`grafana/dcgm-exporter-dashboard.json`](grafana/dcgm-exporter-dashboard.json)

## Contributing and support

Read [CONTRIBUTING.md](CONTRIBUTING.md) before submitting a change. For
community support, [open an issue](https://github.com/NVIDIA/dcgm-exporter/issues/new).
NVIDIA Enterprise customers can access knowledge base articles and support
cases, or [submit a ticket](https://www.nvidia.com/en-us/data-center/products/ai-enterprise-suite/support/).

Report potential security vulnerabilities through the
[NVIDIA Product Security](https://www.nvidia.com/en-us/security/) process, not
through a public issue. See [SECURITY.md](SECURITY.md) for reporting details.

## License

DCGM Exporter source is licensed under the [Apache License, Version 2.0](LICENSE).
Use of the NGC container image is also subject to the
[NVIDIA Software License Agreement](https://www.nvidia.com/en-us/agreements/enterprise-software/nvidia-software-license-agreement/).

## Jobstats-Specific Modifications

Princeton's Jobstats software relies on legacy fields ported from their older [nvidia_gpu_exporter](https://github.com/plazonic/nvidia_gpu_prometheus_exporter). The following changes have been made by Princeton to DCGM-Exporter and are captured in the `jobstats` branch of this repository.

### Aliased metrics

To use this feature take a standard metric as defined in default-counters.csv, e.g.:

```
DCGM_FI_DEV_FB_CAPACITY_BYTES, gauge, Total framebuffer capacity in bytes.
```

and append (comma separated) new metric name, its description and multiplier, e.g.:

```
DCGM_FI_DEV_FB_CAPACITY_BYTES, gauge, Total framebuffer capacity in bytes., nvidia_gpu_memory_total_bytes, Total memory of the GPU device in bytes, 1
```

The multiplier must be a positive integer. The shipped `etc/default-counters.csv` uses the current
unit-normalized DCGM fields, so `nvidia_gpu_duty_cycle` multiplies `DCGM_FI_DEV_GPU_UTIL_RATIO` by 100,
`nvidia_gpu_power_usage_milliwatts` multiplies `DCGM_FI_DEV_BOARD_POWER_WATTS` by 1000, and the memory
aliases use the byte-valued fields with a multiplier of 1. Alias metrics are rendered only when
`--hpc-job-mapping-dir` is set and readable.

### Collect slurm jobid and user running on the particular GPU

This feature relies on the existence of /run/gpustat/GPU-UUID (say /run/gpustat/GPU-8b4054a4-c830-20d4-1111-222222222222) or /run/gpustat/MIG-UUID (say /run/gpustat/MIG-2201f4b1-a001-5ae1-87df-c6ef1d8adfab) containing space separated jobid and uidnumber or just jobid, e.g.:

```
[root@della-l01g2 ~]# cat /run/gpustat/MIG-2201f4b1-a001-5ae1-87df-c6ef1d8adfab
51234567 123456
```

Mapping files named by GPU index (say /run/gpustat/0) or by GPU.MIG-instance (say /run/gpustat/2.0) are also supported.

This information will be appended as labels to appropriate metrics, e.g.:

```
DCGM_FI_DEV_FB_USED_BYTES{gpu="0",UUID="GPU-d6dd33b9-e50e-997c-f303-c8f7312fa498",device="nvidia0",modelName="NVIDIA A100 80GB PCIe",GPU_I_PROFILE="1g.10gb",GPU_I_ID="7",Hostname="della-l01g1",DCGM_FI_DRIVER_VERSION="535.104.05",jobid="51234567",userid="123456"} 8958033920
```

It will also be added as separate metrics:

```
nvidia_gpu_jobId{minor_number="0",name="NVIDIA A100 80GB PCIe",uuid="GPU-d6dd33b9-e50e-997c-f303-c8f7312fa498"} 51234567
nvidia_gpu_jobUid{minor_number="0",name="NVIDIA A100 80GB PCIe",uuid="GPU-d6dd33b9-e50e-997c-f303-c8f7312fa498"} 123456
```

These last changes rely on hpcjob feature of stock dcgm-exporter but renames it to jobid. You will still have to specify --hpc-job-mapping-dir as /run/gpustat or equivalent.

### Maintaining the fork

Jobstats code is kept out of upstream files where possible to ease future merges. Fork-specific code lives in:

- `internal/pkg/counters/types.go` / `counter_config.go` — `AlterFieldName`/`AlterHelp`/`Multiplier` counter fields and 6-field CSV parsing
- `internal/pkg/collector/types.go` — `AlterValue`/`AlterUUID` metric fields and the `jobid`/`userid` attribute names
- `internal/pkg/otlp/attributes.go` — OTLP job ID read from the `jobid` attribute
- `internal/pkg/deviceinfo/device_info_jobstats.go` — MIG UUID collection via `nvidia-smi -L` (one hook in `device_info.go`)
- `internal/pkg/transformation/hpc.go` / `const.go` — `jobid`/`userid` attributes, alias value computation, UUID-named mapping files
- `tests/internal/metriccontract/metrics.go` — accepts 6-field rows in the host-test CSV reader
- `internal/pkg/rendermetrics/render_metrics_jobstats.go` — alias families and `nvidia_gpu_jobId`/`nvidia_gpu_jobUid` (three hooks in `render_metrics.go`)
- `etc/default-counters.csv`, `contrib/` — jobstats defaults and packaging; `etc/dcp-metrics-included.csv` must stay a byte-identical copy of `etc/default-counters.csv`
- `BUILD.bazel` files in the packages above — the Jobstats source and test files must be listed in `srcs`

Hooks in upstream files are marked with `// Jobstats:` comments; search for that marker when resolving merge conflicts.
