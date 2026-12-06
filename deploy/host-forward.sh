#!/bin/sh
# Published host ports arrive on this network namespace's eth0. The gateway
# binds 127.0.0.1 only, so DNAT 8080 and 9090 back to loopback. Failure here
# does not stop the stack: processes in the shared namespace still use 127.0.0.1.
set -u

echo "host-forward: DNAT published ports 8080 and 9090 to 127.0.0.1" >&2
if ! sysctl -w net.ipv4.conf.all.route_localnet=1 >/dev/null 2>&1; then
  echo "host-forward: could not set route_localnet; host publish may not reach the loopback bind" >&2
fi

dnat() {
  port="$1"
  if iptables -t nat -C PREROUTING -p tcp --dport "$port" -j DNAT --to-destination "127.0.0.1:$port" 2>/dev/null; then
    return 0
  fi
  iptables -t nat -A PREROUTING -p tcp --dport "$port" -j DNAT --to-destination "127.0.0.1:$port"
}

if ! dnat 8080 || ! dnat 9090; then
  echo "host-forward: iptables DNAT failed; in-namespace clients can still use 127.0.0.1" >&2
fi
exec sleep infinity
