import { useCallback, useEffect, useRef, useState } from 'react';

const ROW = 32; // Höhe von .period-drum-item

interface Props { label: string; values: string[]; value: string; onChange: (v: string) => void }

/** Rollen-Auswahl: scrollen, klicken, Pfeiltasten. Übernommen wird beim Schließen. */
export function Drum({ label, values, value, onChange }: Props) {
  const [open, setOpen] = useState(false);
  const [marked, setMarked] = useState(0);
  const wrap = useRef<HTMLDivElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const latest = useRef({ values, value, onChange });
  useEffect(() => { latest.current = { values, value, onChange }; });

  const index = useCallback(() => Math.round((list.current?.scrollTop ?? 0) / ROW), []);
  const commit = useCallback((i = index()) => {
    const next = latest.current.values[i];
    setOpen(false);
    if (next !== undefined && next !== latest.current.value) latest.current.onChange(next);
  }, [index]);

  useEffect(() => {
    if (!open) return;
    const i = Math.max(0, latest.current.values.indexOf(latest.current.value));
    setMarked(i);
    list.current!.scrollTop = i * ROW;
    list.current!.focus();
    const outside = (e: MouseEvent) => { if (!wrap.current?.contains(e.target as Node)) commit(); };
    document.addEventListener('click', outside);
    return () => document.removeEventListener('click', outside);
  }, [open, commit]);

  // Mausrad auf dem Knopf wechselt direkt; braucht einen nicht-passiven Listener
  useEffect(() => {
    const el = button.current!;
    const wheel = (e: WheelEvent) => {
      e.preventDefault();
      const { values, value, onChange } = latest.current;
      const next = values[values.indexOf(value) + (e.deltaY > 0 ? 1 : -1)];
      if (next !== undefined) onChange(next);
    };
    el.addEventListener('wheel', wheel, { passive: false });
    return () => el.removeEventListener('wheel', wheel);
  }, []);

  return (
    <div className="period-dropdown-wrap" ref={wrap}>
      <button ref={button} className="period-btn" type="button" aria-haspopup="listbox" aria-expanded={open} aria-label={label + ': ' + value}
        onClick={() => (open ? commit() : setOpen(true))}>
        {value || '–'}
      </button>
      <div className={'period-drum' + (open ? ' is-open' : '')} role="listbox" aria-label={label}>
        {open && (
          <div className="period-drum-inner">
            <div className="period-drum-selector" />
            <div className="period-drum-list" ref={list} tabIndex={0}
              onScroll={() => setMarked(index())}
              onKeyDown={(e) => {
                if (e.key === 'ArrowDown') { e.preventDefault(); list.current!.scrollTop = (index() + 1) * ROW; }
                if (e.key === 'ArrowUp') { e.preventDefault(); list.current!.scrollTop = (index() - 1) * ROW; }
                if (e.key === 'Enter') { e.preventDefault(); commit(); }
                if (e.key === 'Escape') setOpen(false);
              }}>
              {values.map((v, i) => (
                <div key={v} role="option" aria-selected={i === marked}
                  className={'period-drum-item' + (i === marked ? ' is-active' : '')} onClick={() => commit(i)}>
                  {v}
                </div>
              ))}
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
