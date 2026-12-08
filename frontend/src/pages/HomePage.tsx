import React, { useEffect, useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { ArrowRight, Check, Copy, Download, ExternalLink, Flame, Lock, Plus, Radio, Trash2, Unlock } from 'lucide-react';
import { api } from '../lib/api';
import { useAuth } from '../hooks/useAuth';
import { Poll } from '../types';

export const HomePage: React.FC = () => {
  const { user } = useAuth();
  const navigate = useNavigate();
  const [joinSlug, setJoinSlug] = useState('');
  const [polls, setPolls] = useState<Poll[]>([]);
  const [publicPolls, setPublicPolls] = useState<Poll[]>([]);
  const [loadingPolls, setLoadingPolls] = useState(false);
  const [error, setError] = useState('');
  const [copiedSlug, setCopiedSlug] = useState('');

  useEffect(() => {
    api
      .listPublicPolls()
      .then((res) => setPublicPolls(res.polls))
      .catch(() => {});
  }, []);

  useEffect(() => {
    if (!user) {
      setPolls([]);
      return;
    }
    setLoadingPolls(true);
    api
      .listMyPolls()
      .then((res) => setPolls(res.polls))
      .catch((err) => setError(err instanceof Error ? err.message : 'Failed to load polls'))
      .finally(() => setLoadingPolls(false));
  }, [user]);

  const handleJoin = (e: React.FormEvent) => {
    e.preventDefault();
    const cleaned = joinSlug.trim().replace(/^.*\/p\//, '').replace(/[^a-zA-Z0-9_-]/g, '');
    if (cleaned) {
      navigate(`/p/${cleaned}`);
    }
  };

  const copyShareUrl = async (slug: string) => {
    const url = `${window.location.origin}/p/${slug}`;
    await navigator.clipboard.writeText(url);
    setCopiedSlug(slug);
    setTimeout(() => setCopiedSlug(''), 1800);
  };

  const handleToggle = async (poll: Poll) => {
    try {
      const updated = await api.toggleStatus(poll.slug, !poll.isActive);
      setPolls((prev) => prev.map((p) => (p.slug === poll.slug ? updated : p)));
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Update failed');
    }
  };

  const handleDelete = async (slug: string) => {
    try {
      await api.deletePoll(slug);
      setPolls((prev) => prev.filter((p) => p.slug !== slug));
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Delete failed');
    }
  };

  return (
    <div className="container main-content">
      <section className="hero">
        <div>
          <span className="pill pill-live" style={{ marginBottom: 14 }}>
            <span className="dot-pulse" /> Real-Time Redis Pub/Sub + WebSockets
          </span>
          <h1>Launch a poll. Share the link. Watch votes stream live.</h1>
          <p>
            Zero page refreshes. Powered by React, Go (Gin), MongoDB persistence, and Redis atomic
            counters + Pub/Sub broadcasting across every connected audience screen.
          </p>
          <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap' }}>
            <Link to={user ? '/create' : '/signup?next=/create'} className="btn btn-primary">
              <Plus size={18} /> {user ? 'Create Live Poll' : 'Sign Up & Create Poll'}
            </Link>
            {!user && (
              <Link to="/login" className="btn btn-ghost">
                Creator Login <ArrowRight size={16} />
              </Link>
            )}
          </div>
          <div className="stack-badges">
            <span className="pill pill-neutral">React + TS</span>
            <span className="pill pill-neutral">Go (Gin)</span>
            <span className="pill pill-neutral">MongoDB</span>
            <span className="pill pill-neutral">Redis Pub/Sub</span>
          </div>
        </div>

        <div className="card">
          <h3 style={{ margin: '0 0 8px', display: 'flex', alignItems: 'center', gap: 8 }}>
            <Radio size={18} color="#34d399" /> Join an Active Poll
          </h3>
          <p style={{ color: 'var(--text-muted)', fontSize: '0.9rem', margin: '0 0 16px' }}>
            Paste a poll link or 8-character poll code to vote and watch live results.
          </p>
          <form onSubmit={handleJoin}>
            <div className="field">
              <label htmlFor="joinSlug">Poll Code or URL</label>
              <input
                id="joinSlug"
                className="input"
                placeholder="e.g. a1b2c3d4 or https://.../p/a1b2c3d4"
                value={joinSlug}
                onChange={(e) => setJoinSlug(e.target.value)}
              />
            </div>
            <button className="btn btn-primary" style={{ width: '100%' }} type="submit">
              Open Live Poll <ArrowRight size={16} />
            </button>
          </form>
        </div>
      </section>

      {user && (
        <section>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 18 }}>
            <h2 style={{ margin: 0 }}>Your Created Polls ({polls.length})</h2>
            <Link to="/create" className="btn btn-primary btn-sm">
              <Plus size={15} /> Create Poll
            </Link>
          </div>

          {error && <div className="alert alert-error">{error}</div>}

          {loadingPolls ? (
            <div className="card" style={{ color: 'var(--text-muted)' }}>Loading your polls...</div>
          ) : polls.length === 0 ? (
            <div className="card" style={{ textAlign: 'center', padding: 40 }}>
              <p style={{ color: 'var(--text-muted)', marginTop: 0 }}>
                You haven't created a poll yet. Create your first live poll in 10 seconds.
              </p>
              <Link to="/create" className="btn btn-primary">
                <Plus size={16} /> Create Your First Poll
              </Link>
            </div>
          ) : (
            <div className="polls-grid">
              {polls.map((poll) => (
                <div className="poll-card-mini" key={poll.id}>
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
                    <span className={`pill ${poll.isActive ? 'pill-live' : 'pill-closed'}`}>
                      {poll.isActive ? 'Active' : 'Closed'}
                    </span>
                    <span style={{ color: 'var(--text-muted)', fontSize: '0.84rem', fontWeight: 600 }}>
                      {poll.totalVotes} {poll.totalVotes === 1 ? 'vote' : 'votes'}
                    </span>
                  </div>

                  <div style={{ fontWeight: 700, fontSize: '1.03rem', lineHeight: 1.35 }}>
                    {poll.question}
                  </div>

                  <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', marginTop: 'auto' }}>
                    <Link to={`/p/${poll.slug}`} className="btn btn-primary btn-sm">
                      <ExternalLink size={14} /> Open
                    </Link>
                    <button
                      type="button"
                      onClick={() => copyShareUrl(poll.slug)}
                      className="btn btn-ghost btn-sm"
                    >
                      {copiedSlug === poll.slug ? <Check size={14} /> : <Copy size={14} />}
                      {copiedSlug === poll.slug ? 'Copied' : 'Share'}
                    </button>
                    <button
                      type="button"
                      onClick={() => handleToggle(poll)}
                      className="btn btn-ghost btn-sm"
                      title={poll.isActive ? 'Close poll' : 'Reopen poll'}
                    >
                      {poll.isActive ? <Lock size={14} /> : <Unlock size={14} />}
                    </button>
                    <a
                      href={api.exportCsvUrl(poll.slug)}
                      className="btn btn-ghost btn-sm"
                      title="Export CSV"
                    >
                      <Download size={14} />
                    </a>
                    <button
                      type="button"
                      onClick={() => handleDelete(poll.slug)}
                      className="btn btn-danger btn-sm"
                      title="Delete poll"
                    >
                      <Trash2 size={14} />
                    </button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </section>
      )}

      {publicPolls.length > 0 && (
        <section style={{ marginTop: user ? 34 : 0 }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 16 }}>
            <h2 style={{ margin: 0, display: 'flex', alignItems: 'center', gap: 8 }}>
              <Flame size={20} color="#34d399" /> Live Public Polls ({publicPolls.length})
            </h2>
            <span style={{ color: 'var(--text-muted)', fontSize: '0.86rem' }}>
              Click any poll to vote or watch live
            </span>
          </div>
          <div className="polls-grid">
            {publicPolls.map((poll) => (
              <Link to={`/p/${poll.slug}`} className="poll-card-mini" key={`pub-${poll.id}`}>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: 8 }}>
                  <span className={`pill ${poll.isActive ? 'pill-live' : 'pill-closed'}`}>
                    {poll.isActive ? 'Active' : 'Closed'}
                  </span>
                  <span style={{ color: 'var(--text-muted)', fontSize: '0.84rem', fontWeight: 600 }}>
                    {poll.totalVotes} {poll.totalVotes === 1 ? 'vote' : 'votes'}
                  </span>
                </div>
                <div style={{ fontWeight: 700, fontSize: '1.03rem', lineHeight: 1.35 }}>
                  {poll.question}
                </div>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginTop: 'auto', color: '#818cf8', fontSize: '0.86rem', fontWeight: 600 }}>
                  <span>By {poll.ownerName || 'Creator'}</span>
                  <span>Open & Vote →</span>
                </div>
              </Link>
            ))}
          </div>
        </section>
      )}
    </div>
  );
};
