import { useEffect, useRef, useState, type ReactNode } from 'react';
import { api, type Me, type Meta } from './api';
import { ThemeIcon } from './icons';
import { setTheme, themeLabels, themes, useTheme } from './theme';

function ThemeMenu() {
  const theme = useTheme();
  const [open, setOpen] = useState(false);
  const wrap = useRef<HTMLDivElement>(null);
  const timer = useRef<number>(undefined);

  useEffect(() => {
    const outside = (e: MouseEvent) => { if (!wrap.current?.contains(e.target as Node)) setOpen(false); };
    const escape = (e: KeyboardEvent) => { if (e.key === 'Escape') setOpen(false); };
    document.addEventListener('click', outside);
    document.addEventListener('keydown', escape);
    return () => {
      document.removeEventListener('click', outside);
      document.removeEventListener('keydown', escape);
    };
  }, []);

  return (
    <div
      className="footer-theme" ref={wrap}
      onMouseEnter={() => { clearTimeout(timer.current); setOpen(true); }}
      onMouseLeave={() => { timer.current = window.setTimeout(() => setOpen(false), 120); }}
    >
      <button id="theme-menu-toggle" className="btn" type="button" aria-label="Theme auswählen" aria-expanded={open}
        onClick={() => setOpen(true)}>
        <ThemeIcon theme={theme} />
        <span>{themeLabels[theme]}</span>
      </button>
      <div className={'theme-menu' + (open ? ' is-open' : '')}>
        {themes.map((t) => (
          <button key={t} type="button" className={'theme-menu-item' + (t === theme ? ' is-active' : '')}
            tabIndex={open ? 0 : -1} onClick={() => { setTheme(t); setOpen(false); }}>
            <ThemeIcon theme={t} />
            {themeLabels[t]}
          </button>
        ))}
      </div>
    </div>
  );
}

interface Props { title: string; meta: Meta | null; me: Me | null; children: ReactNode }

/** Gemeinsames Gerüst aller Seiten: ein Header, ein Footer. */
export function Layout({ title, meta, me, children }: Props) {
  const theme = useTheme();
  useEffect(() => { document.title = title; }, [title]);

  const links = [
    ...(me?.role === 'admin' ? [
      { href: '/dashboard/', label: 'Dashboard' },
      { href: '/bib/', label: 'QR-Bibliothek' },
      { href: '/einladungen/', label: 'Einladungen' },
      { href: '/interessensabwaegung/', label: 'Interessensabwägung' },
    ] : []),
    ...(me?.role === 'first_admin' ? [{ href: '/einladungen/', label: 'Einladungen' }] : []),
    { href: '/datenschutz/', label: 'Datenschutz' },
  ];

  const built = meta?.build_date ? new Date(meta.build_date) : null;
  const buildLabel = [
    built && !Number.isNaN(built.getTime())
      ? built.toLocaleDateString('de-DE', { day: '2-digit', month: '2-digit', year: 'numeric', timeZone: 'Europe/Berlin' }) : '',
    meta?.version,
  ].filter(Boolean).join(' · ');

  const logout = async () => {
    await api('/auth/logout', { method: 'POST' }).catch(() => undefined);
    location.assign('/login/');
  };

  return (
    <>
      <header className="app-header">
        <h1 className="app-title">{title}</h1>
        <button className="theme-switch" type="button" aria-label={'Theme wechseln: ' + themeLabels[theme]}
          onClick={() => setTheme(themes[(themes.indexOf(theme) + 1) % themes.length])}>
          <ThemeIcon theme={theme} />
        </button>
      </header>
      <main className="app-main">{children}</main>
      <footer className="app-footer">
        <div className="footer-left">
          <span className="footer-date">{buildLabel}</span>
          {links.map((l) => (
            <a key={l.href} href={l.href} aria-current={location.pathname === l.href ? 'page' : undefined}>{l.label}</a>
          ))}
          {me && <button type="button" className="link-button" onClick={logout}>Abmelden</button>}
        </div>
        <div className="footer-right"><ThemeMenu /></div>
      </footer>
    </>
  );
}
