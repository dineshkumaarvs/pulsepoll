import test from 'node:test';
import assert from 'node:assert/strict';
import { calcOptionPercent, formatCountdown, isPollExpired, mergePollEvent, normalizeApiBase } from './pollUtils.ts';
import type { PollView } from '../types.ts';

test('calcOptionPercent computes accurate integer percentages safely', () => {
  assert.equal(calcOptionPercent(0, 0), 0);
  assert.equal(calcOptionPercent(1, 4), 25);
  assert.equal(calcOptionPercent(2, 3), 67);
});

test('isPollExpired and formatCountdown handle timestamps accurately', () => {
  const base = Date.parse('2026-12-08T18:00:00.000Z');
  const future = '2026-12-08T18:05:30.000Z';
  const past = '2026-12-08T17:59:59.000Z';

  assert.equal(isPollExpired(future, base), false);
  assert.equal(isPollExpired(past, base), true);
  assert.equal(formatCountdown(future, base), '05:30 left');
  assert.equal(formatCountdown(past, base), 'Expired');
});

test('mergePollEvent updates live counts, active state, and viewer count', () => {
  const initial: PollView = {
    id: '1',
    slug: 'abc12345',
    question: 'Best runtime?',
    options: [
      { id: 'opt_0', text: 'Go', votes: 1 },
      { id: 'opt_1', text: 'Node', votes: 0 },
    ],
    allowMultiple: false,
    isPublic: true,
    isActive: true,
    totalVotes: 1,
    ownerId: 'u1',
    ownerName: 'Dinesh',
    createdAt: '2026-12-08T18:00:00.000Z',
    isOwner: true,
    hasVoted: false,
    viewerCount: 1,
  };

  const afterVote = mergePollEvent(initial, {
    type: 'vote_update',
    slug: 'abc12345',
    counts: { opt_0: 2, opt_1: 1 },
    totalVotes: 3,
    isActive: true,
    viewerCount: 2,
    recentVote: { optionText: 'Go', timestamp: '2026-12-08T18:00:05.000Z' },
    timestamp: '2026-12-08T18:00:05.000Z',
  });

  assert.equal(afterVote.totalVotes, 3);
  assert.equal(afterVote.options[0].votes, 2);
  assert.equal(afterVote.options[1].votes, 1);
  assert.equal(afterVote.viewerCount, 2);
  assert.equal(afterVote.recentFeed?.[0]?.optionText, 'Go');

  const afterViewer = mergePollEvent(afterVote, {
    type: 'viewer_count',
    slug: 'abc12345',
    totalVotes: 0,
    isActive: false,
    viewerCount: 4,
    timestamp: '2026-12-08T18:00:08.000Z',
  });
  assert.equal(afterViewer.viewerCount, 4);
  assert.equal(afterViewer.totalVotes, 3);
  assert.equal(afterViewer.isActive, true);

  const afterClose = mergePollEvent(afterViewer, {
    type: 'poll_status',
    slug: 'abc12345',
    isActive: false,
    timestamp: '2026-12-08T18:00:10.000Z',
  });
  assert.equal(afterClose.isActive, false);
});

test('normalizeApiBase expands bare Render Blueprint hosts and preserves full URLs', () => {
  assert.equal(normalizeApiBase(''), '');
  assert.equal(normalizeApiBase('pulsepoll-api-5uv1'), 'https://pulsepoll-api-5uv1.onrender.com');
  assert.equal(normalizeApiBase('https://pulsepoll-api-5uv1/'), 'https://pulsepoll-api-5uv1.onrender.com');
  assert.equal(normalizeApiBase('pulsepoll-api-5uv1.onrender.com/'), 'https://pulsepoll-api-5uv1.onrender.com');
  assert.equal(normalizeApiBase('http://localhost:8080/'), 'http://localhost:8080');
  assert.equal(normalizeApiBase('localhost:8080'), 'http://localhost:8080');
});
