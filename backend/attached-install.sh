#!/bin/bash
set -euo pipefail
umask 077

dir=/etc/cloudvpn-attached
interface=cvpn-public
unit="wg-quick@$interface.service"
config="/etc/wireguard/$interface.conf"

fail() { printf '%s\n' "$*" >&2; exit 1; }

[[ $EUID -eq 0 ]] || fail "L’installateur doit être exécuté avec les droits root."
IFS= read -r enrollment
IFS= read -r token
IFS= read -r port
[[ $enrollment == https://* && $token =~ ^[0-9a-f]{64}$ && $port =~ ^[0-9]{1,5}$ ]] || fail "Commande de rattachement invalide."
[[ $port -ge 1 && $port -le 65535 ]] || fail "Port WireGuard invalide."
command -v apt-get >/dev/null && command -v systemctl >/dev/null && [[ -d /run/systemd/system ]] ||
    fail "Un VPS Debian ou Ubuntu avec systemd est requis."

# Prevent parallel setup and preserve any pre-existing interface or installation.
exec 9>/run/lock/cloudvpn-attached.lock
flock -n 9 || fail "Une installation CloudVPN est déjà en cours."
if [[ -f $dir/detached ]]; then
    systemctl stop "$unit"
else
    [[ ! -e $dir && ! -e $config && ! -e /etc/systemd/system/cloudvpn-attached-agent.service ]] ||
        fail "Ce VPS a déjà une installation CloudVPN. Si elle vient d’être détachée, attends l’arrêt de son agent."
fi

export DEBIAN_FRONTEND=noninteractive
apt-get -o Acquire::Retries=3 update
apt-get -o Acquire::Retries=3 -o DPkg::Lock::Timeout=60 install -y \
    wireguard-tools iproute2 iptables python3 conntrack ca-certificates

! ip link show "$interface" >/dev/null 2>&1 || fail "L’interface $interface existe déjà."
[[ -z $(ss -H -lun "sport = :$port") ]] || fail "Le port UDP demandé est déjà utilisé."
python3 - <<'PY'
import ipaddress
import json
import subprocess

for family, prefix in (("-4", "10.78.0.0/24"), ("-6", "fd78::/64")):
    intended = ipaddress.ip_network(prefix)
    routes = json.loads(subprocess.check_output(["ip", "-j", family, "route", "show", "table", "all"]))
    for route in routes:
        destination = route.get("dst", "default")
        if destination != "default" and intended.overlaps(ipaddress.ip_network(destination, strict=False)):
            raise SystemExit(f"Le réseau CloudVPN {prefix} est déjà utilisé sur ce VPS.")
default = json.loads(subprocess.check_output(["ip", "-j", "-4", "route", "get", "1.1.1.1"]))
if not default or not default[0].get("dev"):
    raise SystemExit("Une route IPv4 de sortie est requise.")
PY

work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
wg genkey > "$work/private"
public=$(wg pubkey < "$work/private")
printf 'header = "Authorization: Bearer %s"\n' "$token" |
    curl --config - --proto '=https' --connect-timeout 10 --max-time 60 --fail --silent --show-error \
        --header 'Content-Type: application/json' --data "{\"public_key\":\"$public\"}" \
        --output "$work/enrollment.json" "$enrollment" ||
    fail "Rattachement refusé. Si la commande a expiré ou a déjà été utilisée, génère-en une nouvelle dans CloudVPN."
unset token

python3 - "$work" "$port" <<'PY'
import json
import pathlib
import sys

work = pathlib.Path(sys.argv[1])
response = json.loads((work / "enrollment.json").read_text())
if response["port"] != int(sys.argv[2]) or response["settings"].get("attached") is not True:
    raise SystemExit("Réponse de rattachement CloudVPN invalide.")
(work / "agent.json").write_text(json.dumps(response["settings"]))
(work / "agent.py").write_text(response["agent"])
PY

install -d -m 0700 "$dir"
mkdir -p /etc/wireguard
install -m 0600 "$work/agent.json" "$work/agent.py" "$dir/"
printf '%s\n' "$port" > "$dir/port"
cat > "$dir/firewall.sh" <<'FIREWALL'
#!/bin/bash
set -euo pipefail
umask 077
dir=/etc/cloudvpn-attached
interface=cvpn-public
subnet=10.78.0.0/24
chain=CVPN_ATTACHED_OUT4
port=$(cat "$dir/port")
v4() { iptables -w "$@"; }
v6() { ip6tables -w "$@"; }

down() {
    v6 -D INPUT -i "$interface" -j DROP || true
    v6 -D FORWARD -i "$interface" -j DROP || true
    v6 -D FORWARD -o "$interface" -j DROP || true
    v4 -D INPUT -i "$interface" -j DROP || true
    v4 -D FORWARD -i "$interface" -j "$chain" || true
    v4 -D FORWARD -o "$interface" -j DROP || true
    if [[ -f $dir/wan ]]; then
        local wan
        wan=$(cat "$dir/wan")
        v4 -D INPUT -i "$wan" -p udp --dport "$port" -m comment --comment "$interface" -j ACCEPT || true
        v4 -D FORWARD -i "$wan" -o "$interface" -d "$subnet" -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT || true
        v4 -t nat -D POSTROUTING -o "$wan" -s "$subnet" -m comment --comment "$interface" -j MASQUERADE || true
        if [[ -f $dir/wan-forwarding && -w /proc/sys/net/ipv4/conf/$wan/forwarding ]]; then
            cat "$dir/wan-forwarding" > "/proc/sys/net/ipv4/conf/$wan/forwarding"
        fi
        rm -f -- "$dir/wan" "$dir/wan-forwarding"
    fi
    v4 -F "$chain" || true
    v4 -X "$chain" || true
}

if [[ $1 == down ]]; then
    down
    exit
fi
wan=$(ip -4 route get 1.1.1.1 | awk '{for (i=1; i<NF; i++) if ($i=="dev") {print $(i+1); exit}}')
[[ -n $wan && $wan != "$interface" ]]
# Reserve our own chain before installing any rule. Clean only rules belonging to this interface.
v4 -N "$chain"
trap down ERR
printf '%s\n' "$wan" > "$dir/wan"
v4 -I INPUT -i "$interface" -j DROP
v4 -I INPUT -i "$wan" -p udp --dport "$port" -m comment --comment "$interface" -j ACCEPT
v6 -I INPUT -i "$interface" -j DROP
v6 -I FORWARD -i "$interface" -j DROP
v6 -I FORWARD -o "$interface" -j DROP
for subnet_blocked in 0.0.0.0/8 10.0.0.0/8 100.64.0.0/10 127.0.0.0/8 169.254.0.0/16 172.16.0.0/12 192.168.0.0/16 224.0.0.0/3; do
    v4 -A "$chain" -d "$subnet_blocked" -j DROP
done
v4 -A "$chain" -s "$subnet" -o "$wan" -j ACCEPT
v4 -A "$chain" -j DROP
v4 -I FORWARD -o "$interface" -j DROP
v4 -I FORWARD -i "$wan" -o "$interface" -d "$subnet" -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT
v4 -I FORWARD -i "$interface" -j "$chain"
v4 -t nat -A POSTROUTING -o "$wan" -s "$subnet" -m comment --comment "$interface" -j MASQUERADE
cat "/proc/sys/net/ipv4/conf/$wan/forwarding" > "$dir/wan-forwarding"
printf '1\n' > "/proc/sys/net/ipv4/conf/$wan/forwarding"
printf '1\n' > "/proc/sys/net/ipv4/conf/$interface/forwarding"
trap - ERR
FIREWALL

cat > "$config" <<CONF
[Interface]
Address = 10.78.0.1/24, fd78::1/64
ListenPort = $port
PrivateKey = $(cat "$work/private")
PostUp = /bin/bash $dir/firewall.sh up
PostDown = /bin/bash $dir/firewall.sh down
CONF

cat > /etc/systemd/system/cloudvpn-attached-agent.service <<'UNIT'
[Unit]
After=network-online.target wg-quick@cvpn-public.service
Wants=network-online.target
BindsTo=wg-quick@cvpn-public.service
PartOf=wg-quick@cvpn-public.service

[Service]
Type=simple
ExecStart=/usr/bin/python3 /etc/cloudvpn-attached/agent.py /etc/cloudvpn-attached/agent.json
Restart=on-failure
RestartSec=5s

[Install]
WantedBy=wg-quick@cvpn-public.service
UNIT

rm -f -- "$dir/detached"
systemctl daemon-reload
systemctl enable cloudvpn-attached-agent.service
systemctl enable --now "$unit"
printf '%s\n' "Installation terminée. CloudVPN attend le premier contact de l’agent. Vérifie que le port UDP $port est accessible."
