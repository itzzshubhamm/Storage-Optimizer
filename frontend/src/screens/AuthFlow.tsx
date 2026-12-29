import React, { useState } from 'react';
import {
  AlertCircle,
  AlertTriangle,
  Eye,
  EyeOff,
  Mail,
  RefreshCw,
  ShieldCheck,
} from 'lucide-react';
import * as AppAPI from '../../bindings/storage-pilot/app/app.js';
import type { State as AuthState } from '../../bindings/storage-pilot/internal/auth/models.js';
import { BrandMark } from '../components/BrandMark';
import type { ThemeTokens } from '../lib/constants';
import { parseAuthError, type ParsedAuthError } from '../lib/format';

export type AuthScreenMode =
  | 'splash'
  | 'signin'
  | 'signup'
  | 'verify'
  | 'forgot'
  | 'config_missing';

interface AuthFlowProps {
  mode: AuthScreenMode;
  setMode: (m: AuthScreenMode) => void;
  email: string;
  setEmail: (e: string) => void;
  authMessage?: string;
  t: ThemeTokens;
  onAuthenticated: (state: AuthState) => void;
  onRetryConfig: () => Promise<void>;
}

export function AuthFlow({
  mode,
  setMode,
  email,
  setEmail,
  authMessage,
  t,
  onAuthenticated,
  onRetryConfig,
}: AuthFlowProps) {
  const [password, setPassword] = useState('');
  const [confirmPw, setConfirmPw] = useState('');
  const [showPw, setShowPw] = useState(false);
  const [resetSent, setResetSent] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<ParsedAuthError | null>(null);

  const switchMode = (next: AuthScreenMode) => {
    setError(null);
    setResetSent(false);
    setMode(next);
  };

  if (mode === 'splash') {
    return (
      <div className="flex-1 flex flex-col items-center justify-center p-6">
        <BrandMark className="w-16 h-16 mb-5" spinning />
        <h1 className="text-lg font-semibold tracking-tight">StoragePilot</h1>
        <p className={`text-xs mt-1.5 font-mono ${t.muted}`}>Checking secure session...</p>
        <div className="mt-6 w-40 h-1 rounded-full bg-white/10 overflow-hidden">
          <div className="h-full w-1/2 bg-[#22D3EE] rounded-full animate-pulse" />
        </div>
      </div>
    );
  }

  const handleSignIn = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      const state = await AppAPI.SignIn(email.trim(), password);
      setPassword('');
      onAuthenticated(state);
    } catch (err) {
      const parsed = parseAuthError(err);
      if (parsed.code === 'not_configured') {
        setMode('config_missing');
      } else {
        setError(parsed);
      }
    } finally {
      setSubmitting(false);
    }
  };

  const handleSignUp = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    if (password.length < 6) {
      setError({
        code: 'invalid_input',
        label: 'Invalid input',
        message: 'Password must be at least 6 characters.',
      });
      return;
    }
    if (password !== confirmPw) {
      setError({
        code: 'invalid_input',
        label: 'Passwords do not match',
        message: 'Please make sure both password fields match.',
      });
      return;
    }
    setSubmitting(true);
    try {
      const res = await AppAPI.SignUp(email.trim(), password);
      setPassword('');
      setConfirmPw('');
      if (res.emailVerificationRequired && !res.state.authenticated) {
        setMode('verify');
      } else if (res.state.authenticated) {
        onAuthenticated(res.state);
      } else {
        setMode('verify');
      }
    } catch (err) {
      const parsed = parseAuthError(err);
      if (parsed.code === 'not_configured') {
        setMode('config_missing');
      } else {
        setError(parsed);
      }
    } finally {
      setSubmitting(false);
    }
  };

  const handleReset = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setSubmitting(true);
    try {
      await AppAPI.RequestPasswordReset(email.trim());
      setResetSent(true);
    } catch (err) {
      const parsed = parseAuthError(err);
      if (parsed.code === 'not_configured') {
        setMode('config_missing');
      } else {
        setError(parsed);
      }
    } finally {
      setSubmitting(false);
    }
  };

  const handleRetry = async () => {
    setError(null);
    setSubmitting(true);
    try {
      await onRetryConfig();
    } catch (err) {
      setError(parseAuthError(err));
    } finally {
      setSubmitting(false);
    }
  };

  const pwStrength =
    password.length === 0 ? 0 : password.length < 6 ? 1 : password.length < 9 ? 2 : password.length < 12 ? 3 : 4;

  return (
    <div className="flex-1 flex flex-col items-center justify-center p-6">
      <div className="w-full max-w-[400px]">
        <div className="flex items-center justify-center gap-2.5 mb-6">
          <BrandMark className="w-8 h-8" />
          <span className="text-lg font-semibold tracking-tight">StoragePilot</span>
        </div>

        <div className={`rounded-2xl border p-6 ${t.card}`}>
          {mode === 'signin' && (
            <>
              <h2 className="text-base font-semibold">Sign in to StoragePilot</h2>
              <p className={`text-xs mt-1 ${t.muted}`}>Unlock your local-first workspace.</p>

              {(error || authMessage) && (
                <div className="mt-4 p-3 rounded-lg bg-rose-500/10 border border-rose-500/30 flex items-start gap-2 text-xs text-rose-400">
                  <AlertCircle className="w-4 h-4 shrink-0 mt-0.5" />
                  <div>
                    <div className="font-semibold">{error ? error.label : 'Session notice'}</div>
                    <div className="opacity-90 mt-0.5">{error ? error.message : authMessage}</div>
                  </div>
                </div>
              )}

              <form onSubmit={handleSignIn} className="mt-5 space-y-3.5">
                <div>
                  <label className={`block text-[11px] font-medium mb-1 ${t.muted}`}>Email</label>
                  <input
                    value={email}
                    onChange={(e) => setEmail(e.target.value)}
                    type="email"
                    placeholder="you@example.com"
                    autoComplete="email"
                    required
                    className={`w-full px-3 py-2 rounded-lg border text-xs outline-none ${t.input}`}
                  />
                </div>
                <div>
                  <div className="flex items-center justify-between mb-1">
                    <label className={`text-[11px] font-medium ${t.muted}`}>Password</label>
                    <button
                      type="button"
                      onClick={() => switchMode('forgot')}
                      className="text-[11px] text-[#22D3EE] hover:underline cursor-pointer"
                    >
                      Forgot password?
                    </button>
                  </div>
                  <div className="relative">
                    <input
                      value={password}
                      onChange={(e) => setPassword(e.target.value)}
                      type={showPw ? 'text' : 'password'}
                      autoComplete="current-password"
                      placeholder="Enter your password"
                      required
                      className={`w-full px-3 py-2 pr-9 rounded-lg border text-xs outline-none ${t.input}`}
                    />
                    <button
                      type="button"
                      onClick={() => setShowPw((v) => !v)}
                      aria-label={showPw ? 'Hide password' : 'Show password'}
                      className={`absolute right-2.5 top-2 ${t.muted} cursor-pointer`}
                    >
                      {showPw ? <EyeOff className="w-4 h-4" /> : <Eye className="w-4 h-4" />}
                    </button>
                  </div>
                </div>
                <button
                  type="submit"
                  disabled={submitting}
                  className="w-full py-2 rounded-lg bg-[#22D3EE] hover:bg-[#06B6D4] disabled:opacity-60 text-slate-950 font-semibold text-xs transition-colors cursor-pointer"
                >
                  {submitting ? 'Signing In...' : 'Sign In'}
                </button>
              </form>

              <div className={`mt-4 text-center text-xs ${t.muted}`}>
                New here?{' '}
                <button
                  onClick={() => switchMode('signup')}
                  className="text-[#22D3EE] hover:underline font-medium cursor-pointer"
                >
                  Create Account
                </button>
              </div>
            </>
          )}

          {mode === 'signup' && (
            <>
              <h2 className="text-base font-semibold">Create Account</h2>
              <p className={`text-xs mt-1 ${t.muted}`}>Account sign-in only unlocks the desktop app.</p>

              {error && (
                <div className="mt-4 p-3 rounded-lg bg-rose-500/10 border border-rose-500/30 flex items-start gap-2 text-xs text-rose-400">
                  <AlertCircle className="w-4 h-4 shrink-0 mt-0.5" />
                  <div>
                    <div className="font-semibold">{error.label}</div>
                    <div className="opacity-90 mt-0.5">{error.message}</div>
                  </div>
                </div>
              )}

              <form onSubmit={handleSignUp} className="mt-5 space-y-3.5">
                <div>
                  <label className={`block text-[11px] font-medium mb-1 ${t.muted}`}>Email</label>
                  <input
                    value={email}
                    onChange={(e) => setEmail(e.target.value)}
                    type="email"
                    placeholder="you@example.com"
                    autoComplete="email"
                    required
                    className={`w-full px-3 py-2 rounded-lg border text-xs outline-none ${t.input}`}
                  />
                </div>
                <div>
                  <label className={`block text-[11px] font-medium mb-1 ${t.muted}`}>Password (min 6 chars)</label>
                  <input
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    type="password"
                    autoComplete="new-password"
                    placeholder="Create a password"
                    required
                    className={`w-full px-3 py-2 rounded-lg border text-xs outline-none ${t.input}`}
                  />
                  <div className="mt-1.5 flex gap-1">
                    {[1, 2, 3, 4].map((level) => (
                      <span
                        key={level}
                        className={`h-1 flex-1 rounded ${
                          pwStrength >= level
                            ? pwStrength === 1
                              ? 'bg-rose-400'
                              : pwStrength === 2
                              ? 'bg-amber-400'
                              : 'bg-emerald-400'
                            : 'bg-white/10'
                        }`}
                      />
                    ))}
                  </div>
                </div>
                <div>
                  <label className={`block text-[11px] font-medium mb-1 ${t.muted}`}>Confirm Password</label>
                  <input
                    value={confirmPw}
                    onChange={(e) => setConfirmPw(e.target.value)}
                    type="password"
                    autoComplete="new-password"
                    placeholder="Confirm your password"
                    required
                    className={`w-full px-3 py-2 rounded-lg border text-xs outline-none ${t.input}`}
                  />
                </div>
                <button
                  type="submit"
                  disabled={submitting}
                  className="w-full py-2 rounded-lg bg-[#22D3EE] hover:bg-[#06B6D4] disabled:opacity-60 text-slate-950 font-semibold text-xs cursor-pointer"
                >
                  {submitting ? 'Creating Account...' : 'Create Account'}
                </button>
              </form>
              <button
                onClick={() => switchMode('signin')}
                className={`mt-4 w-full text-center text-xs ${t.muted} hover:text-[#22D3EE] cursor-pointer`}
              >
                ← Back to Sign In
              </button>
            </>
          )}

          {mode === 'verify' && (
            <div className="text-center py-2">
              <div className="w-12 h-12 rounded-2xl bg-[#22D3EE]/12 text-[#22D3EE] flex items-center justify-center mx-auto mb-4">
                <Mail className="w-6 h-6" />
              </div>
              <h2 className="text-base font-semibold">Email Verification Required</h2>
              <p className={`text-xs mt-2 ${t.muted}`}>
                Verification email sent to <span className="font-mono">{email}</span>. Please verify your email before signing in.
              </p>
              <button
                onClick={() => switchMode('signin')}
                className="mt-5 w-full py-2 rounded-lg bg-[#22D3EE] text-slate-950 font-semibold text-xs cursor-pointer"
              >
                Back to Sign In
              </button>
            </div>
          )}

          {mode === 'forgot' && (
            <>
              <h2 className="text-base font-semibold">Reset Password</h2>
              <p className={`text-xs mt-1 ${t.muted}`}>We'll send a password recovery link to your email.</p>
              {error && (
                <div className="mt-4 p-3 rounded-lg bg-rose-500/10 border border-rose-500/30 flex items-start gap-2 text-xs text-rose-400">
                  <AlertCircle className="w-4 h-4 shrink-0 mt-0.5" />
                  <div>
                    <div className="font-semibold">{error.label}</div>
                    <div className="opacity-90 mt-0.5">{error.message}</div>
                  </div>
                </div>
              )}
              {resetSent ? (
                <div className="mt-4 p-3 rounded-lg bg-emerald-500/10 border border-emerald-500/30 text-xs text-emerald-400">
                  Reset link sent to <span className="font-mono">{email}</span>. Check your inbox.
                </div>
              ) : (
                <form onSubmit={handleReset} className="mt-5 space-y-3.5">
                  <input
                    value={email}
                    onChange={(e) => setEmail(e.target.value)}
                    type="email"
                    placeholder="you@example.com"
                    required
                    className={`w-full px-3 py-2 rounded-lg border text-xs outline-none ${t.input}`}
                  />
                  <button
                    type="submit"
                    disabled={submitting}
                    className="w-full py-2 rounded-lg bg-[#22D3EE] hover:bg-[#06B6D4] disabled:opacity-60 text-slate-950 font-semibold text-xs cursor-pointer"
                  >
                    {submitting ? 'Sending...' : 'Send Reset Link'}
                  </button>
                </form>
              )}
              <button
                onClick={() => switchMode('signin')}
                className={`mt-4 w-full text-center text-xs ${t.muted} hover:text-[#22D3EE] cursor-pointer`}
              >
                ← Back to Sign In
              </button>
            </>
          )}

          {mode === 'config_missing' && (
            <>
              <div className="flex items-center gap-2 text-amber-400 mb-3">
                <AlertTriangle className="w-5 h-5" />
                <h2 className="text-base font-semibold">Configuration Missing</h2>
              </div>
              <p className={`text-xs leading-relaxed ${t.muted}`}>
                Authentication requires public configuration keys (<code className="font-mono text-[#22D3EE]">not_configured</code>). Provide them via environment variables or <code className="font-mono">StoragePilot/auth.json</code>:
              </p>
              <pre className={`mt-3 p-3 rounded-lg border font-mono text-[11px] overflow-x-auto ${t.elevated}`}>
{`SUPABASE_URL=https://your-project.supabase.co
SUPABASE_ANON_KEY=<your-public-anon-key>`}
              </pre>
              {error && (
                <p className="mt-2 text-[11px] text-rose-400">{error.message}</p>
              )}
              <button
                onClick={handleRetry}
                disabled={submitting}
                className="mt-4 w-full py-2 rounded-lg bg-[#22D3EE] text-slate-950 font-semibold text-xs flex items-center justify-center gap-1.5 cursor-pointer"
              >
                <RefreshCw className={`w-3.5 h-3.5 ${submitting ? 'animate-spin' : ''}`} />
                Retry Configuration Check
              </button>
            </>
          )}
        </div>

        <div className={`mt-4 flex items-center justify-center gap-1.5 text-[11px] ${t.subtle}`}>
          <ShieldCheck className="w-3.5 h-3.5 text-emerald-400 shrink-0" />
          <span>Your files, paths, and scans stay on this device. Account sign-in only unlocks the app.</span>
        </div>
      </div>
    </div>
  );
}
