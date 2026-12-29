import { ShieldCheck } from 'lucide-react';
import type { State as AuthState } from '../../bindings/storage-pilot/internal/auth/models.js';
import type { ThemeTokens } from '../lib/constants';
import { formatDateTime, type ByteUnit } from '../lib/format';

interface SettingsScreenProps {
  t: ThemeTokens;
  theme: 'dark' | 'light' | 'system';
  setTheme: (th: 'dark' | 'light' | 'system') => void;
  unit: ByteUnit;
  setUnit: (u: ByteUnit) => void;
  sidebarCompact: boolean;
  setSidebarCompact: (v: boolean) => void;
  defaultDupMinSize: string;
  setDefaultDupMinSize: (s: string) => void;
  authState: AuthState;
  onPasswordReset: () => void;
  onSignOut: () => void;
}

export function SettingsScreen({
  t,
  theme,
  setTheme,
  unit,
  setUnit,
  sidebarCompact,
  setSidebarCompact,
  defaultDupMinSize,
  setDefaultDupMinSize,
  authState,
  onPasswordReset,
  onSignOut,
}: SettingsScreenProps) {
  const email = authState.user?.email || '—';
  const verified = Boolean(authState.user?.emailVerified);

  return (
    <div className="max-w-3xl space-y-5">
      <div>
        <h1 className="text-lg font-semibold">Account, Privacy & Settings</h1>
        <p className={`text-xs mt-0.5 ${t.muted}`}>
          Manage your session, local-first privacy preferences, and display units.
        </p>
      </div>

      {/* Account Card */}
      <div className={`rounded-xl border p-5 space-y-4 ${t.card}`}>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-sm font-semibold">Account</h2>
            <p className="text-xs font-mono mt-0.5">{email}</p>
            {authState.expiresAt && (
              <p className={`text-[10px] mt-0.5 ${t.subtle}`}>
                Token expires: {formatDateTime(authState.expiresAt)}
              </p>
            )}
          </div>
          <div className="flex items-center gap-2">
            <span
              className={`text-[10px] px-2 py-0.5 rounded-full font-medium ${
                verified ? 'bg-emerald-500/15 text-emerald-400' : 'bg-amber-500/15 text-amber-400'
              }`}
            >
              {verified ? 'Verified' : 'Unverified'}
            </span>
            <span
              className={`text-[10px] px-2 py-0.5 rounded-full font-medium ${
                authState.offline
                  ? 'bg-amber-500/15 text-amber-400'
                  : 'bg-[#22D3EE]/15 text-[#22D3EE]'
              }`}
            >
              {authState.offline ? 'Offline Grace' : 'Online'}
            </span>
          </div>
        </div>
        <p className={`text-xs ${t.muted}`}>
          Signing out clears your session from OS secure storage. Your local scan history stays safely on this device.
        </p>
        <div className="flex flex-wrap gap-2">
          <button
            onClick={onPasswordReset}
            className={`px-3 py-1.5 rounded-lg border text-xs font-medium ${t.elevated} ${t.hover} cursor-pointer`}
          >
            Request Password Reset
          </button>
          <button
            onClick={onSignOut}
            className="px-3 py-1.5 rounded-lg bg-rose-500/15 text-rose-400 border border-rose-500/30 text-xs font-semibold cursor-pointer"
          >
            Sign Out
          </button>
        </div>
      </div>

      {/* Privacy & Storage Card */}
      <div className={`rounded-xl border p-5 space-y-2 ${t.card}`}>
        <div className="flex items-center gap-2 text-emerald-400">
          <ShieldCheck className="w-4 h-4" />
          <h2 className="text-sm font-semibold">Privacy & Local Storage</h2>
        </div>
        <p className={`text-xs leading-relaxed ${t.muted}`}>
          StoragePilot uploads zero file paths, filenames, hashes, or file contents to any cloud service. Sessions are stored inside your OS-native credential manager (Windows Credential Manager / macOS Keychain / Linux Secret Service). Displayed sizes represent logical file sizes.
        </p>
      </div>

      {/* Appearance & Preferences */}
      <div className={`rounded-xl border p-5 space-y-4 ${t.card}`}>
        <h2 className="text-sm font-semibold">Appearance & Preferences</h2>
        <div className="grid sm:grid-cols-2 gap-4 text-xs">
          <div>
            <label className={`block mb-1.5 font-medium ${t.muted}`}>Theme</label>
            <div className="flex gap-1.5">
              {(['dark', 'light', 'system'] as const).map((th) => (
                <button
                  key={th}
                  onClick={() => setTheme(th)}
                  className={`flex-1 py-1.5 rounded-lg border capitalize cursor-pointer ${
                    theme === th
                      ? 'bg-[#22D3EE] text-slate-950 border-[#22D3EE] font-semibold'
                      : t.elevated
                  }`}
                >
                  {th}
                </button>
              ))}
            </div>
          </div>

          <div>
            <label className={`block mb-1.5 font-medium ${t.muted}`}>Byte Unit Format</label>
            <div className="flex gap-1.5">
              {(
                [
                  ['binary', 'Binary (GiB)'],
                  ['decimal', 'Decimal (GB)'],
                ] as const
              ).map(([id, lbl]) => (
                <button
                  key={id}
                  onClick={() => setUnit(id)}
                  className={`flex-1 py-1.5 rounded-lg border cursor-pointer ${
                    unit === id
                      ? 'bg-[#22D3EE] text-slate-950 border-[#22D3EE] font-semibold'
                      : t.elevated
                  }`}
                >
                  {lbl}
                </button>
              ))}
            </div>
          </div>

          <div>
            <label className={`block mb-1.5 font-medium ${t.muted}`}>Sidebar Default</label>
            <button
              onClick={() => setSidebarCompact(!sidebarCompact)}
              className={`w-full py-1.5 px-3 rounded-lg border text-left ${t.elevated} cursor-pointer`}
            >
              {sidebarCompact ? 'Compact (64px)' : 'Expanded (220px)'}
            </button>
          </div>

          <div>
            <label className={`block mb-1.5 font-medium ${t.muted}`}>Default Duplicate Min Size</label>
            <select
              value={defaultDupMinSize}
              onChange={(e) => setDefaultDupMinSize(e.target.value)}
              className={`w-full py-1.5 px-2.5 rounded-lg border outline-none ${t.input}`}
            >
              <option value="0">Any &gt; 0 B</option>
              <option value="1MB">1 MB</option>
              <option value="10MB">10 MB</option>
              <option value="100MB">100 MB</option>
            </select>
          </div>
        </div>
      </div>
    </div>
  );
}
