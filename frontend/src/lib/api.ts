import { AuthResponse, Poll, PollView, User } from '../types';

const TOKEN_STORAGE_KEY = 'pulsepoll_jwt';
const VOTER_STORAGE_KEY = 'pulsepoll_voter_key';

const rawApi = ((import.meta.env.VITE_API_URL as string | undefined) || '').trim().replace(/\/+$/, '');
export const API_BASE = rawApi && !/^https?:\/\//i.test(rawApi) ? `https://${rawApi}` : rawApi;

export function buildWsUrl(slug: string): string {
  if (API_BASE) {
    const wsOrigin = API_BASE.replace(/^https:/i, 'wss:').replace(/^http:/i, 'ws:');
    return `${wsOrigin}/api/polls/${encodeURIComponent(slug)}/ws`;
  }
  const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  return `${proto}//${window.location.host}/api/polls/${encodeURIComponent(slug)}/ws`;
}

export function getAuthToken(): string {
  return localStorage.getItem(TOKEN_STORAGE_KEY) || '';
}

export function setAuthToken(token: string): void {
  if (token) {
    localStorage.setItem(TOKEN_STORAGE_KEY, token);
  } else {
    localStorage.removeItem(TOKEN_STORAGE_KEY);
  }
}

export function getOrCreateVoterKey(): string {
  let key = localStorage.getItem(VOTER_STORAGE_KEY);
  if (!key || key.length < 8) {
    key = typeof crypto !== 'undefined' && crypto.randomUUID
      ? crypto.randomUUID()
      : `v_${Date.now()}_${Math.random().toString(36).slice(2, 12)}`;
    localStorage.setItem(VOTER_STORAGE_KEY, key);
  }
  return key;
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const token = getAuthToken();
  const headers = new Headers(init.headers || {});
  if (!headers.has('Content-Type') && init.body) {
    headers.set('Content-Type', 'application/json');
  }
  if (token) {
    headers.set('Authorization', `Bearer ${token}`);
  }

  const res = await fetch(`${API_BASE}${path}`, { ...init, headers });
  const text = await res.text();
  let data: unknown = {};
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = { error: text };
    }
  }
  if (!res.ok) {
    const msg = (data as { error?: string })?.error || `Request failed (${res.status})`;
    throw new Error(msg);
  }
  return data as T;
}

export const api = {
  signup: (name: string, email: string, password: string) =>
    request<AuthResponse>('/api/auth/signup', {
      method: 'POST',
      body: JSON.stringify({ name, email, password }),
    }),

  login: (email: string, password: string) =>
    request<AuthResponse>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify({ email, password }),
    }),

  me: () => request<{ user: User }>('/api/auth/me'),

  createPoll: (payload: {
    question: string;
    options: string[];
    allowMultiple: boolean;
    isPublic: boolean;
    expiresInMinutes: number;
  }) =>
    request<Poll>('/api/polls', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),

  listPublicPolls: () => request<{ polls: Poll[] }>('/api/polls/public'),

  listMyPolls: () => request<{ polls: Poll[] }>('/api/polls/mine'),

  getPoll: (slug: string, voterKey: string) =>
    request<PollView>(`/api/polls/${encodeURIComponent(slug)}?voterKey=${encodeURIComponent(voterKey)}`),

  vote: (slug: string, optionIds: string[], voterKey: string) =>
    request<{ poll: Poll; votedOption: string[] }>(`/api/polls/${encodeURIComponent(slug)}/vote`, {
      method: 'POST',
      body: JSON.stringify({ optionIds, voterKey }),
    }),

  toggleStatus: (slug: string, isActive: boolean) =>
    request<Poll>(`/api/polls/${encodeURIComponent(slug)}/status`, {
      method: 'PATCH',
      body: JSON.stringify({ isActive }),
    }),

  deletePoll: (slug: string) =>
    request<{ message: string }>(`/api/polls/${encodeURIComponent(slug)}`, {
      method: 'DELETE',
    }),

  exportCsvUrl: (slug: string) => `${API_BASE}/api/polls/${encodeURIComponent(slug)}/export.csv`,
};
