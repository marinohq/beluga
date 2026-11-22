#!/bin/sh
# NAT router: a home network (HOME_PREFIX.0/24, default 10.89.10) behind one public address on the wan (11.89.20.0/24).
# Outbound connections are masqueraded; inbound connections that the home side didn't start are dropped,
# like an ordinary home router with no port forwarding.
set -eu
prefix=${HOME_PREFIX:-10.89.10}
wan=$(ip -o -4 addr show | awk '$4 ~ /^11\.89\.20\./ {print $2; exit}')
home=$(ip -o -4 addr show | awk -v p="$prefix." 'index($4, p) == 1 {print $2; exit}')
[ -n "$wan" ] && [ -n "$home" ] || { echo "router: interfaces not found" >&2; exit 1; }
iptables -t nat -A POSTROUTING -s "$prefix.0/24" -o "$wan" -j MASQUERADE
iptables -P FORWARD DROP
iptables -A FORWARD -i "$home" -o "$wan" -j ACCEPT
iptables -A FORWARD -i "$wan" -o "$home" -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT
# Like a home router, drop unsolicited packets addressed to the router itself. Besides being realistic, it matters
# for hole punching: an accepted stray packet would get a conntrack entry that occupies the very port pair the next
# outbound punch needs, and masquerading would then pick another port. A dropped packet's entry is never confirmed.
iptables -A INPUT -i "$wan" -m conntrack --ctstate ESTABLISHED,RELATED -j ACCEPT
iptables -A INPUT -i "$wan" -j DROP
echo "router up: $home (home) -> $wan (wan), masquerading"
exec sleep infinity
