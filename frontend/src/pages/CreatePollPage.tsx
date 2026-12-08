import React, { useState } from 'react';
import { Navigate, useNavigate } from 'react-router-dom';
import { Plus, Sparkles, X } from 'lucide-react';
import { api } from '../lib/api';
import { useAuth } from '../hooks/useAuth';

export const CreatePollPage: React.FC = () => {
  const { user, loading } = useAuth();
  const navigate = useNavigate();

  const [question, setQuestion] = useState('');
  const [options, setOptions] = useState(['', '']);
  const [allowMultiple, setAllowMultiple] = useState(false);
  const [isPublic, setIsPublic] = useState(true);
  const [expiresInMinutes, setExpiresInMinutes] = useState(0);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState('');

  if (loading) {
    return <div className="container main-content">Loading session...</div>;
  }
  if (!user) {
    return <Navigate to="/login?next=/create" replace />;
  }

  const updateOption = (idx: number, val: string) => {
    setOptions((prev) => prev.map((o, i) => (i === idx ? val : o)));
  };

  const addOption = () => {
    if (options.length < 10) {
      setOptions((prev) => [...prev, '']);
    }
  };

  const removeOption = (idx: number) => {
    if (options.length > 2) {
      setOptions((prev) => prev.filter((_, i) => i !== idx));
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError('');

    const trimmedQ = question.trim();
    const cleanedOpts = options.map((o) => o.trim()).filter(Boolean);
    if (trimmedQ.length < 5) {
      setError('Question must be at least 5 characters.');
      return;
    }
    if (cleanedOpts.length < 2) {
      setError('Please enter at least 2 options.');
      return;
    }

    setSubmitting(true);
    try {
      const poll = await api.createPoll({
        question: trimmedQ,
        options: cleanedOpts,
        allowMultiple,
        isPublic,
        expiresInMinutes,
      });
      navigate(`/p/${poll.slug}?created=1`);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to create poll');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="container main-content" style={{ maxWidth: 660 }}>
      <div className="card">
        <h2 style={{ marginTop: 0, display: 'flex', alignItems: 'center', gap: 10 }}>
          <Sparkles size={21} color="#818cf8" /> Create a Real-Time Poll
        </h2>
        <p style={{ color: 'var(--text-muted)', marginTop: 0, fontSize: '0.92rem' }}>
          Share the generated URL with your audience to stream live results over WebSockets + Redis Pub/Sub.
        </p>

        {error && <div className="alert alert-error">{error}</div>}

        <form onSubmit={handleSubmit}>
          <div className="field">
            <label htmlFor="question">Poll Question</label>
            <input
              id="question"
              className="input"
              placeholder="e.g. Which backend language should power our next microservice?"
              value={question}
              onChange={(e) => setQuestion(e.target.value)}
              maxLength={220}
              required
            />
          </div>

          <div className="field">
            <label>Options (2 to 10 unique choices)</label>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
              {options.map((opt, idx) => (
                <div key={idx} style={{ display: 'flex', gap: 8 }}>
                  <input
                    className="input"
                    placeholder={`Option ${idx + 1}`}
                    value={opt}
                    onChange={(e) => updateOption(idx, e.target.value)}
                    maxLength={120}
                    required={idx < 2}
                  />
                  {options.length > 2 && (
                    <button
                      type="button"
                      className="btn btn-ghost btn-sm"
                      onClick={() => removeOption(idx)}
                      aria-label={`Remove option ${idx + 1}`}
                    >
                      <X size={16} />
                    </button>
                  )}
                </div>
              ))}
            </div>
            {options.length < 10 && (
              <button
                type="button"
                onClick={addOption}
                className="btn btn-ghost btn-sm"
                style={{ marginTop: 10 }}
              >
                <Plus size={15} /> Add Option
              </button>
            )}
          </div>

          <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 14, marginBottom: 20 }}>
            <div className="field" style={{ marginBottom: 0 }}>
              <label htmlFor="expiry">Auto-Close Timer</label>
              <select
                id="expiry"
                className="input"
                value={expiresInMinutes}
                onChange={(e) => setExpiresInMinutes(Number(e.target.value))}
              >
                <option value={0}>No expiry (manual close)</option>
                <option value={15}>15 minutes</option>
                <option value={60}>1 hour</option>
                <option value={1440}>24 hours</option>
              </select>
            </div>

            <div className="field" style={{ marginBottom: 0 }}>
              <label>Selection Mode</label>
              <label
                style={{
                  display: 'flex',
                  alignItems: 'center',
                  gap: 10,
                  padding: '10px 14px',
                  background: 'rgba(9, 13, 28, 0.8)',
                  border: '1px solid var(--card-border)',
                  borderRadius: 10,
                  cursor: 'pointer',
                  fontWeight: 500,
                }}
              >
                <input
                  type="checkbox"
                  checked={allowMultiple}
                  onChange={(e) => setAllowMultiple(e.target.checked)}
                />
                Allow multiple choices
              </label>
            </div>
          </div>

          <div className="field" style={{ marginBottom: 20 }}>
            <label
              style={{
                display: 'flex',
                alignItems: 'center',
                gap: 10,
                padding: '10px 14px',
                background: 'rgba(9, 13, 28, 0.8)',
                border: '1px solid var(--card-border)',
                borderRadius: 10,
                cursor: 'pointer',
                fontWeight: 500,
              }}
            >
              <input
                type="checkbox"
                checked={isPublic}
                onChange={(e) => setIsPublic(e.target.checked)}
              />
              Show this poll in Live Public Polls on the homepage
            </label>
          </div>

          <button className="btn btn-primary" style={{ width: '100%' }} type="submit" disabled={submitting}>
            {submitting ? 'Publishing Poll...' : 'Launch Live Poll'}
          </button>
        </form>
      </div>
    </div>
  );
};
