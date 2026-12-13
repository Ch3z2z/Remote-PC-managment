"""Validate the common Compose deployment configuration without printing secrets."""
from pathlib import Path
from urllib.parse import urlsplit
import ipaddress, re
p=Path('.env')
if not p.exists(): raise SystemExit('Missing .env; run python3 scripts/init-env.py')
e={}
for line in p.read_text().splitlines():
    if line.strip() and not line.lstrip().startswith('#') and '=' in line:
        k,v=line.split('=',1);e[k.strip()]=v.strip().strip('"\'')
errors=[]
for k in ('POSTGRES_PASSWORD','REDIS_PASSWORD','JWT_SECRET','ADMIN_PASSWORD','GRAFANA_ADMIN_PASSWORD'):
    if len(e.get(k,''))<32:errors.append(f'{k}: use at least 32 characters')
for k in ('POSTGRES_PASSWORD','REDIS_PASSWORD','POSTGRES_DB','POSTGRES_USER'):
    if not re.fullmatch(r'[A-Za-z0-9_-]+',e.get(k,'')):errors.append(f'{k}: use URL-safe alphanumeric, underscore or hyphen')
for k in ('WEB_HTTP_PORT','WEB_HTTPS_PORT','GRAFANA_PORT','PROMETHEUS_PORT'):
    try: assert 1<=int(e[k])<=65535
    except (ValueError,KeyError,AssertionError):errors.append(f'{k}: invalid port')
try:
    u=urlsplit(e.get('PUBLIC_URL',''));site=e.get('SITE_ADDRESS','');local=u.hostname in ('localhost','127.0.0.1','::1')
    if u.scheme not in ('http','https') or not u.hostname or u.path not in ('','/') or u.query or u.fragment or u.username:errors.append('PUBLIC_URL must be an origin')
    reverse_proxy = site == ':80' and e.get('WEB_BIND') in ('127.0.0.1','::1') and u.scheme == 'https' and u.port in (None, 443)
    if not local and not reverse_proxy:
        if u.scheme!='https' or u.port not in (None, 443) or site!=u.hostname or e.get('WEB_HTTP_PORT')!='80' or e.get('WEB_HTTPS_PORT')!='443':errors.append('Public deployment: HTTPS domain SITE_ADDRESS and ports 80/443 required in standard configuration')
        if e.get('WEB_BIND') not in ('0.0.0.0','::'):errors.append('Public deployment: set WEB_BIND=0.0.0.0 (or valid public bind)')
    elif u.scheme=='http' and (u.port or 80)!=int(e.get('WEB_HTTP_PORT','8080')):errors.append('PUBLIC_URL port must match WEB_HTTP_PORT')
    if local and u.scheme=='http' and e.get('WEB_BIND') not in ('127.0.0.1','::1'):errors.append('Local HTTP must bind to loopback')
    mtls = e.get('AGENT_MTLS_ENABLED', 'false').lower()
    if mtls not in ('true', 'false'):
        errors.append('AGENT_MTLS_ENABLED must be true or false')
    elif mtls == 'true':
        if not reverse_proxy:
            errors.append('Agent mTLS requires a public HTTPS origin with the Compose proxy on loopback')
        if not re.fullmatch(r'[0-9a-fA-F]{64}', e.get('AGENT_MTLS_PROXY_SECRET', '')):
            errors.append('AGENT_MTLS_PROXY_SECRET must be a 64-digit hexadecimal secret')
    if e.get('MONITOR_BIND') not in ('127.0.0.1','::1'):errors.append('Monitoring must bind to loopback in default configuration')
    subnet = ipaddress.IPv4Network(e['RMM_SUBNET'])
    dynamic_range = ipaddress.IPv4Network(e['RMM_IP_RANGE'])
    proxy = ipaddress.IPv4Address(e['PROXY_IP'])
    if not dynamic_range.subnet_of(subnet) or dynamic_range.num_addresses < 8:
        errors.append('RMM_IP_RANGE must be a range of at least eight addresses within RMM_SUBNET')
    if proxy not in subnet or proxy in dynamic_range or proxy in (subnet.network_address, subnet.network_address + 1, subnet.broadcast_address):
        errors.append('PROXY_IP must be a usable address inside RMM_SUBNET outside RMM_IP_RANGE')
except (ValueError,KeyError):errors.append('Invalid URL or Docker network configuration')
if errors:raise SystemExit('\n'.join(errors))
print('Deployment environment: OK (configuration only; not a live TLS/network test)')
