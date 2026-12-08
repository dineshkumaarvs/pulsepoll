import React from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { BarChart3, LogIn, LogOut, Plus, UserCheck } from 'lucide-react';
import { useAuth } from '../hooks/useAuth';

export const Navbar: React.FC = () => {
  const { user, logout } = useAuth();
  const navigate = useNavigate();

  const handleLogout = () => {
    logout();
    navigate('/');
  };

  return (
    <header className="nav">
      <div className="container nav-inner">
        <Link to="/" className="brand">
          <span className="brand-mark">
            <BarChart3 size={19} />
          </span>
          <span>PulsePoll</span>
          <span className="pill pill-live" style={{ padding: '2px 8px', fontSize: '0.68rem' }}>
            Live
          </span>
        </Link>

        <nav className="nav-actions">
          {user ? (
            <>
              <span className="pill pill-neutral" title={user.email}>
                <UserCheck size={14} /> {user.name}
              </span>
              <Link to="/create" className="btn btn-primary btn-sm">
                <Plus size={16} /> New Poll
              </Link>
              <button onClick={handleLogout} className="btn btn-ghost btn-sm" type="button">
                <LogOut size={15} /> Sign Out
              </button>
            </>
          ) : (
            <>
              <Link to="/login" className="btn btn-ghost btn-sm">
                <LogIn size={15} /> Login
              </Link>
              <Link to="/signup" className="btn btn-primary btn-sm">
                Create Account
              </Link>
            </>
          )}
        </nav>
      </div>
    </header>
  );
};
