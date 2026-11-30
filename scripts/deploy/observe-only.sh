#!/bin/sh
# observe-only.sh — default deploy/rollback script for services that
# Touch Grass monitors but does not release. It refuses every deploy and
# rollback with EX_CONFIG (78) so a click in the console can never
# restart or replace a workload whose releases another pipeline owns.
# Install: sudo install -m 0755 observe-only.sh /opt/touchgrass/scripts/
set -eu

printf '%s\n' 'This Touch Grass service is for monitoring. Use its owning release workflow for deploy or rollback.' >&2
exit 78
