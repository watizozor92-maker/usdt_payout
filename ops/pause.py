"""Run on the web host. Keep only the signed query API available over TLS."""
from pathlib import Path
import subprocess
import shutil
import re

site = Path('/usr/local/nginx/conf/vhost/up.rwny.cn.conf')
nginx = '/usr/local/nginx/sbin/nginx'
original = site.read_text()
if '# payout maintenance' in original:
    raise SystemExit('Already paused')
backup = Path('/root/up.rwny.cn.before-payout-pause')
if backup.exists():
    raise SystemExit('Backup already exists')
config, n = re.subn(r'location\s+/\s*\{\s*proxy_pass http://127\.0\.0\.1:8088;', '''# payout maintenance
        location / { return 503; }
        location = /api/v1/withdraw/query {
              client_max_body_size 16k;
              proxy_pass http://127.0.0.1:8088/api/v1/withdraw/query;''', original)
if n != 1:
    raise SystemExit('Unexpected proxy configuration')
shutil.copy2(site, backup)
try:
    site.write_text(config)
    subprocess.run([nginx, '-t'], check=True)
    subprocess.run([nginx, '-s', 'reload'], check=True)
except Exception:
    shutil.copy2(backup, site)
    raise
