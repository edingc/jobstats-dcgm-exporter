%global debug_package %{nil}
%global user prometheus
%global group prometheus

Name:    jobstats-dcgm-exporter
Version: 4.8.0_4.10.0_jobstats
Release: 1%{?dist}
Summary: NVIDIA GPU metrics exporter for Prometheus leveraging DCGM with Jobstats patches
License: Apache2
URL:     https://github.com/NVIDIA/dcgm-exporter

Source0: %{name}
Source1: %{name}.service
Source2: %{name}.default
Source3: default-counters.csv
Source4: dcp-metrics-included.csv

%if 0%{?fedora} >= 19
BuildRequires: systemd-rpm-macros
%endif
%{?systemd_requires}
Requires(pre): shadow-utils

%description
Exposes GPU metrics exporter for Prometheus leveraging NVIDIA DCGM.

%prep
/bin/true

%build
/bin/true

%install
mkdir -vp %{buildroot}%{_sharedstatedir}/prometheus
install -D -m 755 %{SOURCE0} %{buildroot}%{_bindir}/%{name}
install -D -m 644 %{SOURCE1} %{buildroot}%{_unitdir}/%{name}.service
install -D -m 644 %{SOURCE2} %{buildroot}%{_sysconfdir}/default/%{name}
install -D -m 644 %{SOURCE3} %{buildroot}%{_sysconfdir}/dcgm-exporter/default-counters.csv
install -D -m 644 %{SOURCE4} %{buildroot}%{_sysconfdir}/dcgm-exporter/dcp-metrics-included.csv

%pre
getent group prometheus >/dev/null || groupadd -r prometheus
getent passwd prometheus >/dev/null || \
  useradd -r -g prometheus -d %{_sharedstatedir}/prometheus -s /sbin/nologin \
          -c "Prometheus services" prometheus
exit 0

%post
%systemd_post %{name}.service

%preun
%systemd_preun %{name}.service

%postun
%systemd_postun %{name}.service

%files
%defattr(-,root,root,-)
%{_bindir}/%{name}
%config(noreplace) %{_sysconfdir}/default/%{name}
%config(noreplace) %{_sysconfdir}/dcgm-exporter/default-counters.csv
%config(noreplace) %{_sysconfdir}/dcgm-exporter/dcp-metrics-included.csv
%dir %attr(755, %{user}, %{group}) %{_sharedstatedir}/prometheus
%{_unitdir}/%{name}.service
