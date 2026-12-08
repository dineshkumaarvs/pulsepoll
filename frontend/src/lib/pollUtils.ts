import type { PollEvent, PollView } from '../types.ts';

export function calcOptionPercent(votes: number, totalVotes: number): number {
  if (totalVotes <= 0 || votes <= 0) return 0;
  return Math.round((votes / totalVotes) * 100);
}

export function isPollExpired(expiresAtIso?: string, nowMs: number = Date.now()): boolean {
  if (!expiresAtIso) return false;
  const ts = Date.parse(expiresAtIso);
  if (Number.isNaN(ts)) return false;
  return nowMs >= ts;
}

export function formatCountdown(expiresAtIso?: string, nowMs: number = Date.now()): string {
  if (!expiresAtIso) return '';
  const diff = Date.parse(expiresAtIso) - nowMs;
  if (Number.isNaN(diff) || diff <= 0) return 'Expired';
  const totalSec = Math.floor(diff / 1000);
  const hrs = Math.floor(totalSec / 3600);
  const mins = Math.floor((totalSec % 3600) / 60);
  const secs = totalSec % 60;
  if (hrs > 0) return `${hrs}h ${String(mins).padStart(2, '0')}m left`;
  return `${String(mins).padStart(2, '0')}:${String(secs).padStart(2, '0')} left`;
}

export function mergePollEvent(prev: PollView, ev: PollEvent): PollView {
  if (ev.type === 'viewer_count') {
    return {
      ...prev,
      viewerCount: ev.viewerCount !== undefined ? ev.viewerCount : prev.viewerCount,
    };
  }

  const nextOptions = ev.counts
    ? prev.options.map((opt) => ({
        ...opt,
        votes: ev.counts?.[opt.id] ?? opt.votes,
      }))
    : prev.options;

  let nextFeed = prev.recentFeed || [];
  if (ev.feed && ev.feed.length > 0) {
    nextFeed = ev.feed;
  } else if (ev.recentVote) {
    nextFeed = [ev.recentVote, ...nextFeed].slice(0, 8);
  }

  return {
    ...prev,
    options: nextOptions,
    totalVotes: ev.totalVotes !== undefined ? ev.totalVotes : prev.totalVotes,
    isActive: ev.isActive !== undefined ? ev.isActive : prev.isActive,
    viewerCount: ev.viewerCount !== undefined ? ev.viewerCount : prev.viewerCount,
    recentFeed: nextFeed,
  };
}

/** Normalizes VITE_API_URL, expanding bare Render Blueprint service hosts to .onrender.com. */
export function normalizeApiBase(raw: string): string {
  const cleaned = (raw || '').trim().replace(/\/+$/, '');
  if (!cleaned) return '';

  const withScheme = /^https?:\/\//i.test(cleaned)
    ? cleaned
    : `${/^localhost\b/i.test(cleaned) ? 'http' : 'https'}://${cleaned}`;

  try {
    const parsed = new URL(withScheme);
    if (
      parsed.hostname &&
      !parsed.hostname.includes('.') &&
      parsed.hostname.toLowerCase() !== 'localhost' &&
      !parsed.hostname.startsWith('[')
    ) {
      parsed.hostname = `${parsed.hostname}.onrender.com`;
    }
    return `${parsed.origin}${parsed.pathname.replace(/\/+$/, '')}`;
  } catch {
    return withScheme;
  }
}
