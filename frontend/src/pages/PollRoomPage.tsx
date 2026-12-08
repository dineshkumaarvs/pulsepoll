import React, { useEffect, useMemo, useRef, useState } from 'react';
import { useParams, useSearchParams } from 'react-router-dom';
import { QRCodeSVG } from 'qrcode.react';
import {
  Activity,
  Check,
  CheckCircle2,
  Circle,
  Copy,
  Download,
  Eye,
  Lock,
  QrCode,
  Square,
  CheckSquare,
  Trophy,
  Unlock,
  Wifi,
  WifiOff,
} from 'lucide-react';
import { api, buildWsUrl, getOrCreateVoterKey } from '../lib/api';
import { calcOptionPercent, formatCountdown, isPollExpired, mergePollEvent } from '../lib/pollUtils';
import { PollEvent, PollView } from '../types';

export const PollRoomPage: React.FC = () => {
  const { slug = '' } = useParams();
  const [searchParams] = useSearchParams();
  const justCreated = searchParams.get('created') === '1';

  const voterKey = useMemo(() => getOrCreateVoterKey(), []);
  const [poll, setPoll] = useState<PollView | null>(null);
  const [selected, setSelected] = useState<string[]>([]);
  const [loading, setLoading] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');
  const [wsConnected, setWsConnected] = useState(false);
  const [copied, setCopied] = useState(false);
  const [showQR, setShowQR] = useState(false);
  const [liveFlash, setLiveFlash] = useState(false);
  const [nowMs, setNowMs] = useState(() => Date.now());

  const wsRef = useRef<WebSocket | null>(null);
  const reconnectTimer = useRef<number | null>(null);
  const flashTimer = useRef<number | null>(null);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setError('');

    api
      .getPoll(slug, voterKey)
      .then((data) => {
        if (cancelled) return;
        setPoll(data);
        if (data.votedOptions?.length) {
          setSelected(data.votedOptions);
        }
      })
      .catch((err) => {
        if (!cancelled) setError(err instanceof Error ? err.message : 'Poll not found');
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });

    return () => {
      cancelled = true;
    };
  }, [slug, voterKey]);

  useEffect(() => {
    if (!slug) return;
    let disposed = false;
    let attempt = 0;

    const connect = () => {
      if (disposed) return;
      const ws = new WebSocket(buildWsUrl(slug));
      wsRef.current = ws;

      ws.onopen = () => {
        attempt = 0;
        setWsConnected(true);
      };

      ws.onmessage = (evt) => {
        try {
          const ev = JSON.parse(evt.data) as PollEvent;
          if (ev.type === 'vote_update') {
            setLiveFlash(true);
            if (flashTimer.current !== null) clearTimeout(flashTimer.current);
            flashTimer.current = window.setTimeout(() => setLiveFlash(false), 1400);
          }
          setPoll((prev) => (prev ? mergePollEvent(prev, ev) : prev));
        } catch {
          // ignore malformed frames
        }
      };

      ws.onclose = () => {
        setWsConnected(false);
        if (!disposed) {
          const delay = Math.min(5000, 800 * Math.pow(1.5, attempt));
          attempt += 1;
          reconnectTimer.current = window.setTimeout(connect, delay);
        }
      };

      ws.onerror = () => {
        ws.close();
      };
    };

    connect();

    return () => {
      disposed = true;
      if (reconnectTimer.current !== null) {
        clearTimeout(reconnectTimer.current);
      }
      if (flashTimer.current !== null) {
        clearTimeout(flashTimer.current);
      }
      wsRef.current?.close();
    };
  }, [slug]);

  useEffect(() => {
    if (!poll?.expiresAt || !poll.isActive) return;
    const id = window.setInterval(() => setNowMs(Date.now()), 1000);
    return () => clearInterval(id);
  }, [poll?.expiresAt, poll?.isActive]);

  const toggleSelect = (optId: string) => {
    if (!poll || !poll.isActive || poll.hasVoted) return;
    if (poll.allowMultiple) {
      setSelected((prev) =>
        prev.includes(optId) ? prev.filter((id) => id !== optId) : [...prev, optId]
      );
    } else {
      setSelected([optId]);
    }
  };

  const handleVote = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!poll || selected.length === 0 || poll.hasVoted || !poll.isActive) return;

    setSubmitting(true);
    setError('');
    try {
      const res = await api.vote(poll.slug, selected, voterKey);
      setPoll((prev) =>
        prev
          ? {
              ...prev,
              ...res.poll,
              hasVoted: true,
              votedOptions: res.votedOption,
            }
          : prev
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to submit vote');
    } finally {
      setSubmitting(false);
    }
  };

  const handleToggleStatus = async () => {
    if (!poll) return;
    try {
      const updated = await api.toggleStatus(poll.slug, !poll.isActive);
      setPoll((prev) => (prev ? { ...prev, isActive: updated.isActive } : prev));
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to toggle poll status');
    }
  };

  const shareUrl = `${window.location.origin}/p/${slug}`;
  const copyUrl = async () => {
    await navigator.clipboard.writeText(shareUrl);
    setCopied(true);
    setTimeout(() => setCopied(false), 1800);
  };

  if (loading) {
    return (
      <div className="container main-content" style={{ maxWidth: 740 }}>
        <div className="card">Connecting to live poll...</div>
      </div>
    );
  }

  if (!poll) {
    return (
      <div className="container main-content" style={{ maxWidth: 740 }}>
        <div className="card">
          <div className="alert alert-error" style={{ marginBottom: 0 }}>
            {error || 'Poll not found.'}
          </div>
        </div>
      </div>
    );
  }

  const effectiveActive = poll.isActive && !isPollExpired(poll.expiresAt, nowMs);
  const countdownText = formatCountdown(poll.expiresAt, nowMs);
  const maxVotes = Math.max(...poll.options.map((o) => o.votes), 0);

  return (
    <div className="container main-content" style={{ maxWidth: 760 }}>
      {justCreated && (
        <div className="alert alert-success">
          Poll published! Share the URL below so everyone sees votes update instantaneously.
        </div>
      )}

      <div className="card">
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: 10, marginBottom: 16 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
            <span className={`pill ${effectiveActive ? 'pill-live' : 'pill-closed'}`}>
              {effectiveActive && <span className="dot-pulse" />}
              {effectiveActive ? 'Voting Open' : 'Poll Closed'}
            </span>
            <span className="pill pill-neutral">
              {wsConnected ? <Wifi size={13} color="#34d399" /> : <WifiOff size={13} color="#f59e0b" />}
              {wsConnected ? 'Live Stream' : 'Reconnecting'}
            </span>
            <span className="pill pill-neutral">
              <Eye size={13} /> {poll.viewerCount} watching
            </span>
            {countdownText && <span className="pill pill-neutral">{countdownText}</span>}
            {liveFlash && <span className="pill flash-badge">+1 live vote</span>}
          </div>

          <span style={{ color: 'var(--text-muted)', fontSize: '0.86rem' }}>
            By <strong>{poll.ownerName || 'Creator'}</strong>
          </span>
        </div>

        <h1 style={{ margin: '0 0 8px', fontSize: '1.65rem', lineHeight: 1.28 }}>{poll.question}</h1>
        <p style={{ margin: 0, color: 'var(--text-muted)', fontSize: '0.9rem' }}>
          {poll.allowMultiple ? 'Multiple selections allowed' : 'Select one option'} •{' '}
          <strong>{poll.totalVotes}</strong> total {poll.totalVotes === 1 ? 'vote' : 'votes'}
          {poll.expiresAt && ` • Closes ${new Date(poll.expiresAt).toLocaleString()}`}
        </p>

        {error && (
          <div className="alert alert-error" style={{ marginTop: 16, marginBottom: 0 }}>
            {error}
          </div>
        )}

        <form onSubmit={handleVote}>
          <div className="option-list">
            {poll.options.map((opt) => {
              const pct = calcOptionPercent(opt.votes, poll.totalVotes);
              const isSelected = selected.includes(opt.id);
              const isMine = poll.hasVoted && poll.votedOptions?.includes(opt.id);
              const isWinner = poll.totalVotes > 0 && opt.votes === maxVotes;

              return (
                <button
                  key={opt.id}
                  type="button"
                  disabled={!effectiveActive || poll.hasVoted}
                  onClick={() => toggleSelect(opt.id)}
                  className={`option-row ${isSelected && !poll.hasVoted ? 'selected' : ''} ${isMine ? 'voted-mine' : ''}`}
                >
                  <div
                    className={`option-fill ${isWinner ? 'winner' : ''}`}
                    style={{ width: `${pct}%` }}
                  />
                  <div className="option-content">
                    <div className="option-left">
                      {isMine ? (
                        <CheckCircle2 size={20} color="#10b981" />
                      ) : poll.allowMultiple ? (
                        isSelected ? <CheckSquare size={20} color="#818cf8" /> : <Square size={20} color="#64748b" />
                      ) : isSelected ? (
                        <CheckCircle2 size={20} color="#818cf8" />
                      ) : (
                        <Circle size={20} color="#64748b" />
                      )}
                      <span>{opt.text}</span>
                      {isWinner && (
                        <span className="leader-tag">
                          <Trophy size={11} /> Leading
                        </span>
                      )}
                    </div>
                    <div className="option-stats">
                      <span className="option-pct">{pct}%</span>
                      <span className="option-votes">
                        {opt.votes} {opt.votes === 1 ? 'vote' : 'votes'}
                      </span>
                    </div>
                  </div>
                </button>
              );
            })}
          </div>

          {!poll.hasVoted && effectiveActive ? (
            <button
              type="submit"
              className="btn btn-primary"
              style={{ width: '100%' }}
              disabled={selected.length === 0 || submitting}
            >
              {submitting ? 'Submitting Vote...' : 'Cast Vote'}
            </button>
          ) : (
            <div style={{ color: 'var(--text-muted)', fontSize: '0.9rem', textAlign: 'center', fontWeight: 500 }}>
              {poll.hasVoted
                ? 'Your vote is locked in. Results continue updating live as new votes arrive.'
                : 'This poll is closed. Final results are displayed above.'}
            </div>
          )}
        </form>

        <hr style={{ border: 'none', borderTop: '1px solid var(--card-border)', margin: '24px 0' }} />

        <div>
          <label style={{ display: 'block', fontSize: '0.84rem', color: 'var(--text-muted)', marginBottom: 8, fontWeight: 600 }}>
            Share Live Poll Link
          </label>
          <div className="share-box">
            <code>{shareUrl}</code>
            <button type="button" onClick={copyUrl} className="btn btn-primary btn-sm">
              {copied ? <Check size={14} /> : <Copy size={14} />}
              {copied ? 'Copied' : 'Copy'}
            </button>
            <button type="button" onClick={() => setShowQR((v) => !v)} className="btn btn-ghost btn-sm">
              <QrCode size={15} /> QR
            </button>
          </div>

          {showQR && (
            <div style={{ marginTop: 16, display: 'inline-block', padding: 14, background: '#fff', borderRadius: 12 }}>
              <QRCodeSVG value={shareUrl} size={150} />
            </div>
          )}
        </div>

        {poll.recentFeed && poll.recentFeed.length > 0 && (
          <div style={{ marginTop: 22, paddingTop: 18, borderTop: '1px solid var(--card-border)' }}>
            <div style={{ fontSize: '0.84rem', color: 'var(--text-muted)', fontWeight: 600, display: 'flex', alignItems: 'center', gap: 6 }}>
              <Activity size={14} color="#34d399" /> Recent Live Votes (Redis Stream)
            </div>
            <div className="feed-list">
              {poll.recentFeed.slice(0, 5).map((item, idx) => (
                <div className="feed-item" key={`${item.timestamp}-${idx}`}>
                  <span>Vote cast for <strong>{item.optionText}</strong></span>
                  <span style={{ color: 'var(--text-muted)', fontSize: '0.78rem', whiteSpace: 'nowrap' }}>
                    {new Date(item.timestamp).toLocaleTimeString()}
                  </span>
                </div>
              ))}
            </div>
          </div>
        )}

        {poll.isOwner && (
          <div style={{ marginTop: 20, display: 'flex', gap: 10, flexWrap: 'wrap', paddingTop: 18, borderTop: '1px solid var(--card-border)' }}>
            <button type="button" onClick={handleToggleStatus} className="btn btn-ghost btn-sm">
              {poll.isActive ? <Lock size={14} /> : <Unlock size={14} />}
              {poll.isActive ? 'Close Poll' : 'Reopen Poll'}
            </button>
            <a href={api.exportCsvUrl(poll.slug)} target="_blank" rel="noreferrer" className="btn btn-ghost btn-sm">
              <Download size={14} /> Export CSV
            </a>
          </div>
        )}
      </div>
    </div>
  );
};
