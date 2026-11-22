#!/bin/sh
# Network namespace for the nodes behind the router: default route via the router, then hold the namespace open.
# (The Go image is distroless and can't set routes itself, so its node joins this container's network.)
set -eu
gw=${GATEWAY:-10.89.10.2}
ip route replace default via "$gw"
echo "home host up: default route via $gw"
exec sleep infinity
