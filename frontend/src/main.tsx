import { StrictMode, useEffect, useState } from 'react';
import { createRoot } from 'react-dom/client';
import './styles/global.css';
import './styles/dashboard.css';
import './styles/bib.css';
import './styles/privacy.css';
import './styles/error.css';
import './styles/extra.css';
import datenschutz from '../../docs/rechtstexte/datenschutz.html?raw';
import abwaegung from '../../docs/rechtstexte/interessenabwaegung.html?raw';
import { api, type Me, type Meta } from './api';
import { Layout } from './Layout';
import { Dashboard } from './pages/Dashboard';
import { Hint } from './pages/Hint';
import { Invitations } from './pages/Invitations';
import { LegalText } from './pages/LegalText';
import { Library } from './pages/Library';
import { Login } from './pages/Login';
import { initTheme } from './theme';

type Access = 'public' | 'login' | 'admin' | 'invite';

const pages: Record<string, { title: string; access: Access }> = {
  '/datenschutz/': { title: 'Datenschutzerklärung', access: 'public' },
  '/hinweis/': { title: 'Hinweis', access: 'public' },
  '/login/': { title: 'Anmeldung', access: 'login' },
  '/dashboard/': { title: 'Dashboard', access: 'admin' },
  '/bib/': { title: 'QR-Bibliothek', access: 'admin' },
  '/interessensabwaegung/': { title: 'Interessenabwägung', access: 'admin' },
  '/einladungen/': { title: 'Einladungen', access: 'invite' },
};

const path = location.pathname.endsWith('/') ? location.pathname : location.pathname + '/';
const home = (me: Me) => (me.role === 'admin' ? '/dashboard/' : '/einladungen/');

function App() {
  const page = pages[path] ?? pages['/datenschutz/'];
  const [meta, setMeta] = useState<Meta | null>(null);
  const [me, setMe] = useState<Me | null>(null);
  const [ready, setReady] = useState(false);

  useEffect(() => {
    (async () => {
      const m = await api<Meta>('/api/meta').catch(() => null);
      setMeta(m);
      // Anmeldestatus gibt es nur auf der Admin-Domain
      let user: Me | null = null;
      if (page.access !== 'public' || (m && new URL(m.admin_url).hostname === location.hostname)) {
        user = await api<Me>('/api/me').catch(() => null);
      }
      if (page.access === 'login' && user) return location.replace(home(user));
      if ((page.access === 'admin' || page.access === 'invite') && !user) return location.replace('/login/');
      if (page.access === 'admin' && user?.role !== 'admin') return location.replace('/einladungen/');
      setMe(user);
      setReady(true);
    })();
  }, [page]);

  return (
    <Layout title={page.title} meta={meta} me={me}>
      {ready && (
        <>
          {path === '/hinweis/' && meta && <Hint url={meta.fallback_url} />}
          {path === '/login/' && <Login />}
          {path === '/dashboard/' && meta && <Dashboard meta={meta} />}
          {path === '/bib/' && <Library />}
          {path === '/einladungen/' && <Invitations />}
          {path === '/interessensabwaegung/' && <LegalText date="07.12.2026" html={abwaegung} />}
          {path === '/datenschutz/' && <LegalText date="07.12.2026" html={datenschutz} />}
        </>
      )}
    </Layout>
  );
}

initTheme();
createRoot(document.getElementById('root')!).render(<StrictMode><App /></StrictMode>);
