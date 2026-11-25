#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Prints an inventory of this machine as key=value lines. It only reads; it changes nothing.
# Usage: sh host-probe.sh [MODELS_DIR [PORT...]]
# It runs on the GPU host; inventory.sh sends it there over SSH. POSIX sh only.
set -u

root="${SFM_PROBE_ROOT:-}" # tests point this at a fake /sys, /proc, /dev and /etc
models_dir="${1:-/srv/sfm/models}"
[ "$#" -gt 0 ] && shift
[ "$#" -gt 0 ] || set -- 8000 8001 8002 8003

kv() { printf '%s=%s\n' "$1" "$2"; }
have() { command -v "$1" >/dev/null 2>&1; }

# free_gib DIR: free space, in whole GiB, of the filesystem holding DIR or its nearest existing parent.
free_gib() {
  d="$1"
  while [ ! -d "$d" ] && [ "$d" != "/" ]; do d="$(dirname "$d")"; done
  df -Pk "$d" 2>/dev/null | awk 'NR == 2 { printf "%d", $4 / 1048576 }'
}

kv probe.version 1
kv host.name "$(hostname 2>/dev/null || echo unknown)"
os=""
[ -r "$root/etc/os-release" ] && os="$(sed -n 's/^PRETTY_NAME=//p' "$root/etc/os-release" | sed -n '1p' | tr -d '"')"
kv host.os "${os:-unknown}"
kv host.kernel "$(uname -r 2>/dev/null || echo unknown)"
kv host.arch "$(uname -m 2>/dev/null || echo unknown)"
mem=""
[ -r "$root/proc/meminfo" ] && mem="$(awk '/^MemTotal:/ { printf "%d", $2 / 1024 }' "$root/proc/meminfo")"
kv host.mem_total_mib "${mem:-unknown}"

# --- Docker ---------------------------------------------------------------------------------
docker_ok=no
runtimes=""
if ! have docker; then
  kv docker.user_can_run not-installed
elif ver="$(docker version --format '{{.Server.Version}}' 2>/dev/null)" && [ -n "$ver" ]; then
  docker_ok=yes
  kv docker.user_can_run yes
  kv docker.server_version "$ver"
  kv docker.compose_version "$(docker compose version --short 2>/dev/null || echo unavailable)"
  runtimes="$(docker info --format '{{range $k, $v := .Runtimes}}{{$k}} {{end}}' 2>/dev/null | sed 's/ *$//' | tr ' ' ',')"
  kv docker.runtimes "${runtimes:-unknown}"
  docker_root="$(docker info --format '{{.DockerRootDir}}' 2>/dev/null)"
  kv docker.root_dir "${docker_root:-unknown}"
  [ -n "$docker_root" ] && kv disk.docker_free_gib "$(free_gib "$docker_root")"
else
  kv docker.user_can_run no
fi

# --- GPUs (from sysfs, so it works without vendor tools) ---------------------------------------
n=0
vendors=""
for card in "$root"/sys/class/drm/card[0-9]*; do
  [ -r "$card/device/vendor" ] || continue
  case "${card##*/}" in *-*) continue ;; esac # connectors such as card0-HDMI-A-1
  vid="$(cat "$card/device/vendor")"
  case "$vid" in
    0x10de) vendor=nvidia ;;
    0x1002) vendor=amd ;;
    0x8086) vendor=intel ;;
    *) vendor=other ;;
  esac
  pci="$(sed -n 's/^PCI_SLOT_NAME=//p' "$card/device/uevent" 2>/dev/null)"
  driver="$(sed -n 's/^DRIVER=//p' "$card/device/uevent" 2>/dev/null)"
  pci_id="$(sed -n 's/^PCI_ID=//p' "$card/device/uevent" 2>/dev/null | tr 'A-F' 'a-f')"
  render=""
  for r in "$card"/device/drm/renderD*; do
    [ -e "$r" ] && { render="${r##*/}"; break; }
  done

  model=""
  total=""
  used=""
  if [ "$vendor" = nvidia ] && have nvidia-smi; then
    # nvidia-smi prints the bus id as 00000000:01:00.0; sysfs uses 0000:01:00.0.
    row="$(nvidia-smi --query-gpu=pci.bus_id,name,memory.total,memory.used --format=csv,noheader,nounits 2>/dev/null |
      awk -F', ' -v want="$pci" '{ id = tolower($1); if (substr(id, length(id) - length(want) + 1) == want) print }')"
    model="$(printf '%s' "$row" | awk -F', ' '{ print $2 }')"
    total="$(printf '%s' "$row" | awk -F', ' '{ print $3 }')"
    used="$(printf '%s' "$row" | awk -F', ' '{ print $4 }')"
  fi
  if [ -z "$total" ] && [ -r "$card/device/mem_info_vram_total" ]; then # amdgpu
    total="$(awk '{ printf "%d", $1 / 1048576 }' "$card/device/mem_info_vram_total")"
    used="$(awk '{ printf "%d", $1 / 1048576 }' "$card/device/mem_info_vram_used" 2>/dev/null)"
  fi
  if [ -z "$model" ] && have lspci && [ -n "$pci" ]; then
    model="$(lspci -s "$pci" 2>/dev/null | sed -n '1s/^[^:]*:[^:]*: //p')"
  fi

  kv "gpu.$n.vendor" "$vendor"
  kv "gpu.$n.pci" "${pci:-unknown}"
  kv "gpu.$n.pci_id" "${pci_id:-unknown}"
  kv "gpu.$n.model" "${model:-unknown}"
  kv "gpu.$n.driver" "${driver:-none}"
  kv "gpu.$n.vram_total_mib" "${total:-unknown}"
  kv "gpu.$n.vram_used_mib" "${used:-unknown}"
  if [ -n "$render" ] && [ -e "$root/dev/dri/$render" ]; then
    kv "gpu.$n.render_node" "/dev/dri/$render"
  else
    kv "gpu.$n.render_node" none
  fi
  vendors="$vendors $vendor"
  n=$((n + 1))
done
kv gpu.count "$n"

# --- What a container needs to reach each vendor's GPUs ----------------------------------------
has_vendor() { case " $vendors " in *" $1 "*) return 0 ;; *) return 1 ;; esac; }
render_nodes=0
for r in "$root"/dev/dri/renderD*; do
  [ -e "$r" ] && render_nodes=$((render_nodes + 1))
done

if ! has_vendor nvidia; then
  kv runtime.nvidia n/a
elif case ",$runtimes," in *,nvidia,*) true ;; *) false ;; esac || have nvidia-ctk; then
  kv runtime.nvidia yes
else
  kv runtime.nvidia no
fi
if ! has_vendor amd; then
  kv runtime.amd n/a
elif [ -e "$root/dev/kfd" ] && [ "${render_nodes:-0}" -gt 0 ]; then
  kv runtime.amd yes
else
  kv runtime.amd no
fi
if ! has_vendor intel; then
  kv runtime.intel n/a
elif [ "${render_nodes:-0}" -gt 0 ]; then
  kv runtime.intel yes
else
  kv runtime.intel no
fi
for g in video render; do
  gid="$(awk -F: -v g="$g" '$1 == g { print $3 }' "$root/etc/group" 2>/dev/null)"
  kv "group.${g}_gid" "${gid:-none}"
done

# --- Tools that sfm-models pull needs on the host ---------------------------------------------
for tool in curl sha256sum; do
  if have "$tool"; then kv "tools.$tool" yes; else kv "tools.$tool" no; fi
done

# --- Disk --------------------------------------------------------------------------------------
kv disk.models_dir "$models_dir"
kv disk.models_free_gib "$(free_gib "$models_dir")"
# Whether this user can write there: the directory itself, or the nearest existing parent.
d="$models_dir"
while [ ! -d "$d" ] && [ "$d" != "/" ]; do d="$(dirname "$d")"; done
if [ -w "$d" ]; then kv disk.models_writable yes; else kv disk.models_writable no; fi

# --- Ports -------------------------------------------------------------------------------------
listening="$(cat "$root/proc/net/tcp" "$root/proc/net/tcp6" 2>/dev/null | awk '
  function hex(s,    i, v) { v = 0; s = toupper(s); for (i = 1; i <= length(s); i++) v = v * 16 + index("0123456789ABCDEF", substr(s, i, 1)) - 1; return v }
  $4 == "0A" { k = split($2, a, ":"); print hex(a[k]) }' | sort -n | uniq)"
kv ports.listening "$(printf '%s' "$listening" | tr '\n' ',' | sed 's/,$//')"

containers=""
[ "$docker_ok" = yes ] && containers="$(docker ps --format '{{.Names}}|{{.Image}}|{{.Ports}}|{{.Networks}}|{{.Label "com.docker.compose.project"}}' 2>/dev/null)"
host_net="$(printf '%s\n' "$containers" | awk -F'|' '$4 == "host" { printf "%s%s (%s)", sep, $1, $2; sep = ", " }')"

for port in "$@"; do
  # A published port counts even without a listening socket: with the userland proxy off,
  # Docker forwards it by NAT only.
  owner="$(printf '%s\n' "$containers" | awk -F'|' -v p=":$port->" 'index($3, p) { printf "%s (%s)", $1, $2; exit }')"
  project="$(printf '%s\n' "$containers" | awk -F'|' -v p=":$port->" 'index($3, p) { print $5; exit }')"
  if [ -z "$owner" ] && ! printf '%s\n' "$listening" | grep -qx "$port"; then
    kv "port.$port" free
    continue
  fi
  kv "port.$port" in-use
  if [ -n "$owner" ]; then
    kv "port.$port.owner" "container $owner"
    [ -n "$project" ] && kv "port.$port.project" "$project"
  elif [ -n "$host_net" ]; then
    kv "port.$port.owner" "unknown; host-network containers: $host_net"
  else
    kv "port.$port.owner" "unknown; not a container that publishes it"
  fi
done

i=0
printf '%s\n' "$containers" | while IFS= read -r line; do
  [ -n "$line" ] || continue
  kv "container.$i" "$line"
  i=$((i + 1))
done
