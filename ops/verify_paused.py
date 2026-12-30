"""Verify on host. Do not print order details, credentials or signed requests."""
import hashlib
import hmac
import json
import sqlite3
import subprocess
import sys
import urllib.parse
import urllib.request
import urllib.error

container, base, path = sys.argv[1:]
info = json.loads(subprocess.check_output(['docker', 'inspect', container]))[0]
env = dict(v.split('=', 1) for v in info['Config']['Env'])
assert env['PAYOUT_PAUSED'] == 'true'
assert not {'TRON_PRIVATE_KEY', 'TRON_API_KEY', 'CALLBACK_KEY'} & env.keys()
assert info['HostConfig']['ReadonlyRootfs']
assert info['Config']['User'] == '21088:21088'
assert all(not m['RW'] for m in info['Mounts'])
db = sqlite3.connect('file:' + path + '?mode=ro', uri=True)
order, number = db.execute('SELECT merchant_order_no,withdraw_no FROM payout_orders LIMIT 1').fetchone()
fields = {'appId': env['APP_ID'], 'merchantOrderNo': order}
canonical = '&'.join(k + '=' + v for k, v in sorted(fields.items()))
fields['signature'] = hmac.new(env['APP_SECRET'].encode(), canonical.encode(), hashlib.sha256).hexdigest()
client = urllib.request.build_opener(urllib.request.ProxyHandler({}))
with client.open(base + '/api/v1/withdraw/query', urllib.parse.urlencode(fields).encode(), timeout=5) as r:
    result = json.load(r)
    assert result['data']['withdraw_no'] == number
for endpoint in ['/withdraw', '/api/v1/withdraw']:
    try:
        client.open(base + endpoint, b'', timeout=5)
    except urllib.error.HTTPError as err:
        assert err.code == 503
    else:
        raise RuntimeError('withdrawal route not paused')
print('Read-only container, signed lookup, both pause checks OK')
