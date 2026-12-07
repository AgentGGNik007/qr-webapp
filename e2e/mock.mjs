// Mock für Google-OIDC (mit PKCE-Prüfung) und die Discord-Invite-API. Nur für Tests.
import { createHash, createSign, generateKeyPairSync, randomBytes } from 'node:crypto';
import { createServer } from 'node:http';

const ISSUER = 'http://mock:9000';
const GUILD = '1364171332778070018';
const { privateKey, publicKey } = generateKeyPairSync('rsa', { modulusLength: 2048 });
const jwk = { ...publicKey.export({ format: 'jwk' }), kid: 'k', alg: 'RS256', use: 'sig' };
const codes = new Map();
const state = { email: 'admin@example.test', discord: 'ok' };

const b64 = (v) => Buffer.from(typeof v === 'string' ? v : JSON.stringify(v)).toString('base64url');
const idToken = (claims) => {
  const head = `${b64({ alg: 'RS256', kid: 'k' })}.${b64(claims)}`;
  return `${head}.${createSign('RSA-SHA256').update(head).sign(privateKey).toString('base64url')}`;
};
const json = (res, status, body) => {
  res.writeHead(status, { 'content-type': 'application/json' });
  res.end(JSON.stringify(body));
};

createServer((req, res) => {
  const url = new URL(req.url, ISSUER);
  let body = '';
  req.on('data', (c) => (body += c));
  req.on('end', () => {
    switch (true) {
      case url.pathname === '/control':
        Object.assign(state, Object.fromEntries(url.searchParams));
        return json(res, 200, state);
      case url.pathname === '/.well-known/openid-configuration':
        return json(res, 200, {
          issuer: ISSUER, authorization_endpoint: `${ISSUER}/auth`, token_endpoint: `${ISSUER}/token`,
          jwks_uri: `${ISSUER}/keys`, id_token_signing_alg_values_supported: ['RS256'],
        });
      case url.pathname === '/keys':
        return json(res, 200, { keys: [jwk] });
      case url.pathname === '/auth': {
        const q = url.searchParams;
        if (q.get('code_challenge_method') !== 'S256' || !q.get('state') || !q.get('nonce')) return json(res, 400, {});
        const code = randomBytes(16).toString('hex');
        codes.set(code, { nonce: q.get('nonce'), challenge: q.get('code_challenge'), client: q.get('client_id'), email: state.email });
        const back = new URL(q.get('redirect_uri'));
        back.searchParams.set('code', code);
        back.searchParams.set('state', q.get('state'));
        res.writeHead(302, { location: back.href });
        return res.end();
      }
      case url.pathname === '/token': {
        const form = new URLSearchParams(body);
        const entry = codes.get(form.get('code'));
        codes.delete(form.get('code'));
        const challenge = createHash('sha256').update(form.get('code_verifier') ?? '').digest('base64url');
        if (!entry || challenge !== entry.challenge) return json(res, 400, { error: 'invalid_grant' });
        const now = Math.floor(Date.now() / 1000);
        return json(res, 200, {
          access_token: 'x', token_type: 'Bearer',
          id_token: idToken({ iss: ISSUER, aud: entry.client, sub: entry.email, iat: now, exp: now + 600, nonce: entry.nonce, email: entry.email, email_verified: true }),
        });
      }
      case url.pathname.startsWith('/discord/invites/'):
        if (state.discord === 'down') return json(res, 500, {});
        if (url.pathname.endsWith('/abgelaufen')) return json(res, 404, {});
        return json(res, 200, { guild: { id: url.pathname.endsWith('/fremd') ? '1' : GUILD } });
      default:
        return json(res, 404, {});
    }
  });
}).listen(9000, '0.0.0.0');
