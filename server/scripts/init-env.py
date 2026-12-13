from pathlib import Path
import secrets, os
p=Path('.env')
if p.exists(): raise SystemExit('.env already exists; refusing to overwrite')
content=Path('.env.example').read_text()
keys=['POSTGRES_PASSWORD','REDIS_PASSWORD','JWT_SECRET','ADMIN_PASSWORD','GRAFANA_ADMIN_PASSWORD','AGENT_MTLS_PROXY_SECRET']
content='\n'.join(line.split('=',1)[0]+'='+secrets.token_hex(32) if line.split('=',1)[0] in keys and line.endswith('=') else line for line in content.splitlines())+'\n'
fd=os.open(p,os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600)
with os.fdopen(fd,'w') as f: f.write(content)
print('Created .env. Edit PUBLIC_URL, SITE_ADDRESS, bind addresses and ports before deployment.')
