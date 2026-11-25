#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
# shellcheck source=infra/models/tests/helpers.sh
. "$(dirname "$0")/helpers.sh"

probe="$KIT/scripts/host-probe.sh"
root="$TMP/root"

# value KEY: the value of one key in the last probe output.
value() { printf '%s\n' "$OUT" | sed -n "s/^$1=//p"; }

tcp_row() { # LOCAL_HEX_ADDR:PORT STATE
  printf '   0: %s 00000000:0000 %s 00000000:00000000 00:00000000 00000000     0        0 1 1 0 100 0 0 10 0\n' "$1" "$2"
}

# A host with two Radeon cards, Docker, a listener on 22, 6333, 8000 (IPv6), 8002 and 8004,
# and an established (not listening) connection on 8001.
make_host() {
  rm -rf "$root"
  mkdir -p "$root/etc" "$root/proc/net" "$root/dev/dri" "$root/sys/class/drm"
  printf 'NAME="Ubuntu"\nPRETTY_NAME="Ubuntu 24.04.1 LTS"\n' > "$root/etc/os-release"
  printf 'root:x:0:\nvideo:x:44:\nrender:x:110:\n' > "$root/etc/group"
  printf 'MemTotal:       65837412 kB\nMemFree:        1000 kB\n' > "$root/proc/meminfo"
  {
    echo '  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode'
    tcp_row 00000000:0016 0A
    tcp_row 00000000:18BD 0A
    tcp_row 0100007F:1F41 01
    tcp_row 00000000:1F42 0A
    tcp_row 00000000:1F44 0A
  } > "$root/proc/net/tcp"
  {
    echo '  sl  local_address                         remote_address                        st'
    tcp_row 00000000000000000000000000000000:1F40 0A
  } > "$root/proc/net/tcp6"
  : > "$root/dev/kfd"
  : > "$root/dev/dri/renderD128"
  : > "$root/dev/dri/renderD129"
  add_card 0 0x1002 1002:744C amdgpu 0000:03:00.0 renderD128 25753026560 327155712
  add_card 1 0x1002 1002:744C amdgpu 0000:07:00.0 renderD129 21458059264 0
  mkdir -p "$root/sys/class/drm/card0-HDMI-A-1"

  stub hostname 'echo gpu-amd'
  stub uname 'case "$1" in -r) echo 6.8.0-45-generic ;; -m) echo x86_64 ;; esac'
  stub df 'printf "Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/nvme0n1p2 960302096 400000000 432013312 49%% /\n"'
  stub lspci 'echo "${2#0000:} VGA compatible controller: Advanced Micro Devices, Inc. [AMD/ATI] Navi 31 [Radeon RX 7900 XT/7900 XTX] (rev c8)"'
  stub docker '
case "$1 $2" in
  "version --format") echo 27.3.1 ;;
  "compose version") echo 2.29.7 ;;
  "info --format") case "$3" in *Runtimes*) echo "io.containerd.runc.v2 runc " ;; *) echo /var/lib/docker ;; esac ;;
  "ps --format") printf "vllm-test|vllm/vllm-openai-xpu:v0.30.0||host|\nother|example/api:1|0.0.0.0:8002->80/tcp, [::]:8002->80/tcp|bridge|other-stack\n" ;;
esac'
}

add_card() { # INDEX VENDOR PCI_ID DRIVER SLOT RENDER [VRAM_TOTAL VRAM_USED]
  local dev="$root/sys/class/drm/card$1/device"
  mkdir -p "$dev/drm/card$1" "$dev/drm/$6"
  echo "$2" > "$dev/vendor"
  printf 'DRIVER=%s\nPCI_CLASS=30000\nPCI_ID=%s\nPCI_SLOT_NAME=%s\n' "$4" "$3" "$5" > "$dev/uevent"
  if [ -n "${7:-}" ]; then
    echo "$7" > "$dev/mem_info_vram_total"
    echo "$8" > "$dev/mem_info_vram_used"
  fi
}

# SFM_TEST_SH=dash runs the probe with dash, the sh of Ubuntu hosts.
probe_host() { SFM_PROBE_ROOT="$root" run "${SFM_TEST_SH:-sh}" "$probe" "$@"; }

test_probe_reports_amd_gpus_from_sysfs() {
  make_host
  probe_host /srv/sfm/models
  assert_eq "$CODE" 0 "exit code"
  assert_eq "$(value probe.version)" 1
  assert_eq "$(value host.name)" gpu-amd
  assert_eq "$(value host.os)" "Ubuntu 24.04.1 LTS"
  assert_eq "$(value host.kernel)" 6.8.0-45-generic
  assert_eq "$(value host.mem_total_mib)" 64294
  assert_eq "$(value gpu.count)" 2 "the HDMI connector is not a GPU"
  assert_eq "$(value gpu.0.vendor)" amd
  assert_eq "$(value gpu.0.pci)" 0000:03:00.0
  assert_eq "$(value gpu.0.pci_id)" 1002:744c
  assert_eq "$(value gpu.0.driver)" amdgpu
  assert_eq "$(value gpu.0.vram_total_mib)" 24560
  assert_eq "$(value gpu.0.vram_used_mib)" 312
  assert_eq "$(value gpu.0.render_node)" /dev/dri/renderD128
  assert_contains "$(value gpu.0.model)" "Radeon RX 7900"
  assert_eq "$(value gpu.1.vram_total_mib)" 20464
  assert_eq "$(value runtime.amd)" yes
  assert_eq "$(value runtime.nvidia)" n/a
  assert_eq "$(value runtime.intel)" n/a
  assert_eq "$(value group.video_gid)" 44
  assert_eq "$(value group.render_gid)" 110
  assert_eq "$(value docker.user_can_run)" yes
  assert_eq "$(value docker.server_version)" 27.3.1
  assert_eq "$(value docker.compose_version)" 2.29.7
  assert_eq "$(value docker.runtimes)" io.containerd.runc.v2,runc
  assert_eq "$(value disk.models_dir)" /srv/sfm/models
  assert_eq "$(value disk.models_free_gib)" 412
  assert_eq "$(value disk.docker_free_gib)" 412
}

test_probe_reports_whether_the_models_dir_is_writable() {
  make_host
  mkdir -p "$TMP/models"
  probe_host "$TMP/models/qwen"
  assert_eq "$(value disk.models_writable)" yes "a missing directory under a writable parent"
  chmod a-w "$TMP/models"
  probe_host "$TMP/models/qwen"
  assert_eq "$(value disk.models_writable)" no "a missing directory under a read-only parent"
  chmod u+w "$TMP/models"
}

test_probe_reports_port_owner() {
  make_host
  probe_host /srv/sfm/models 8000 8001 8002 8003
  assert_eq "$(value ports.listening)" 22,6333,8000,8002,8004
  assert_eq "$(value port.8000)" in-use "a listener on IPv6 only still holds the port"
  assert_eq "$(value port.8000.owner)" "unknown; host-network containers: vllm-test (vllm/vllm-openai-xpu:v0.30.0)"
  assert_eq "$(value port.8001)" free "an established connection is not a listener"
  assert_eq "$(value port.8002)" in-use
  assert_eq "$(value port.8002.owner)" "container other (example/api:1)"
  assert_eq "$(value port.8003)" free
  assert_eq "$(value port.8002.project)" "other-stack"
  assert_eq "$(value port.8000.project)" "" "no project for a listener that is not a published port"
  assert_eq "$(value container.0)" "vllm-test|vllm/vllm-openai-xpu:v0.30.0||host|"
}

test_probe_reports_compose_project_and_tools() {
  make_host
  stub docker '
case "$1 $2" in
  "version --format") echo 27.3.1 ;;
  "ps --format") printf "sfm-rerank|ghcr.io/ggml-org/llama.cpp:server-rocm-b12627|0.0.0.0:8002->8080/tcp|sfm-rerank_default|sfm-rerank\n" ;;
esac'
  stub curl
  stub sha256sum
  probe_host /srv/sfm/models 8002
  assert_eq "$(value port.8002.owner)" "container sfm-rerank (ghcr.io/ggml-org/llama.cpp:server-rocm-b12627)"
  assert_eq "$(value port.8002.project)" sfm-rerank
  assert_eq "$(value tools.curl)" yes
  assert_eq "$(value tools.sha256sum)" yes
}

test_probe_counts_a_published_port_without_a_listener() {
  make_host
  probe_host /srv/sfm/models 9000
  assert_eq "$(value port.9000)" free
  stub docker '
case "$1 $2" in
  "version --format") echo 27.3.1 ;;
  "ps --format") printf "web|example/web:2|0.0.0.0:9000->80/tcp|bridge|\n" ;;
esac'
  probe_host /srv/sfm/models 9000
  assert_eq "$(value port.9000)" in-use "Docker forwards it by NAT when the userland proxy is off"
  assert_eq "$(value port.9000.owner)" "container web (example/web:2)"
}

test_probe_defaults_to_the_kit_ports() {
  make_host
  probe_host
  assert_eq "$(value disk.models_dir)" /srv/sfm/models
  assert_eq "$(value port.8000)" in-use
  assert_eq "$(value port.8003)" free
}

test_probe_reads_nvidia_memory_from_nvidia_smi() {
  make_host
  rm -rf "$root/sys/class/drm/card1" "$root/dev/kfd"
  add_card 0 0x10de 10DE:2684 nvidia 0000:01:00.0 renderD128
  stub nvidia-smi 'echo "00000000:01:00.0, NVIDIA GeForce RTX 4090, 24564, 811"'
  stub docker '
case "$1 $2" in
  "version --format") echo 27.3.1 ;;
  "compose version") echo 2.29.7 ;;
  "info --format") case "$3" in *Runtimes*) echo "io.containerd.runc.v2 nvidia runc " ;; *) echo /var/lib/docker ;; esac ;;
esac'
  probe_host
  assert_eq "$(value gpu.count)" 1
  assert_eq "$(value gpu.0.vendor)" nvidia
  assert_eq "$(value gpu.0.model)" "NVIDIA GeForce RTX 4090"
  assert_eq "$(value gpu.0.vram_total_mib)" 24564
  assert_eq "$(value gpu.0.vram_used_mib)" 811
  assert_eq "$(value runtime.nvidia)" yes
  assert_eq "$(value runtime.amd)" n/a
}

test_probe_reports_unknown_memory_for_intel() {
  make_host
  rm -rf "$root/sys/class/drm/card0" "$root/sys/class/drm/card1" "$root/dev/kfd" "$root/dev/dri/renderD129"
  add_card 0 0x8086 8086:E211 xe 0000:03:00.0 renderD128
  probe_host
  assert_eq "$(value gpu.0.vendor)" intel
  assert_eq "$(value gpu.0.driver)" xe
  assert_eq "$(value gpu.0.vram_total_mib)" unknown "no sysfs memory counter for this driver"
  assert_eq "$(value runtime.intel)" yes
}

test_probe_survives_without_docker_access() {
  make_host
  stub docker 'echo "permission denied while trying to connect to the Docker daemon socket" >&2; exit 1'
  probe_host
  assert_eq "$CODE" 0 "exit code"
  assert_eq "$(value docker.user_can_run)" no
  assert_eq "$(value docker.server_version)" ""
  assert_eq "$(value port.8002)" in-use "ports come from /proc, not from Docker"
  assert_eq "$(value port.8002.owner)" "unknown; not a container that publishes it"
}

run_tests "$@"
