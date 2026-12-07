export type Role = 'admin' | 'first_admin';
export interface Meta { version: string; build_date: string; fallback_url: string; public_url: string; admin_url: string }
export interface Me { role: Role; email: string }
export interface QRItem { stamp: string; label: string; png: string; svg: string }
export interface Period { offset: number; label: string; month?: string; kw_label?: string; year: number }
export interface Stats {
  shlink_available: boolean; total: number; period: number; today: number;
  labels: string[]; values: (number | null)[]; period_title: string;
  min_week_offset: number; min_month_offset: number; periods: Period[];
}
export interface Zone { x: number; y: number; w: number; h: number }
export interface Layout { size: number; min_logo: number; max_logo: number; zones: Zone[]; placeholder: string }
export interface Invitation { id: number; email: string; created_at: number; expires_at: number; used: boolean; sent: boolean }

export class ApiError extends Error {
  constructor(public status: number, message: string) { super(message); }
}

export async function api<T>(path: string, init?: { method?: string; json?: unknown; body?: FormData }): Promise<T> {
  let res: Response;
  try {
    res = await fetch(path, {
      method: init?.method ?? (init?.json !== undefined || init?.body ? 'POST' : 'GET'),
      headers: init?.json !== undefined ? { 'Content-Type': 'application/json' } : undefined,
      body: init?.json !== undefined ? JSON.stringify(init.json) : init?.body,
    });
  } catch {
    throw new ApiError(0, 'Verbindungsfehler');
  }
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    // Abgelaufene Sitzung: zurück zur Anmeldung
    if (res.status === 401 && path !== '/api/me' && path !== '/auth/login') location.assign('/login/');
    throw new ApiError(res.status, (data as { error?: string }).error ?? 'Fehler');
  }
  return data as T;
}

export const message = (e: unknown) => (e instanceof Error ? e.message : 'Fehler');
