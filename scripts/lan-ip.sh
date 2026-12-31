#!/usr/bin/env bash
# This Mac's address on the house LAN, as a speaker reaches it. Prints nothing
# and exits 1 while there is none.
#
# 169.254.x.x is none: macOS gives en0 one itself when DHCP has not answered,
# and nothing else in the house can reach it. Taken for the address at a boot,
# it left every song cast to a speaker loading for five hours (2026-12-31).
ip=$(ipconfig getifaddr en0 2>/dev/null)
case "$ip" in
  "" | 169.254.*) exit 1 ;;
esac
echo "$ip"
