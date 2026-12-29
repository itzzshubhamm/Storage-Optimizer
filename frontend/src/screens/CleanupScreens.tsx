import { useCallback, useEffect, useState } from 'react';
import { AlertTriangle, CheckCircle2, RefreshCw, ShieldAlert } from 'lucide-react';
import * as AppAPI from '../../bindings/storage-pilot/app/app.js';
import type {
  Candidate,
  Preview,
  Result as CleanupResult,
} from '../../bindings/storage-pilot/internal/cleanup/models.js';
import type { ThemeTokens } from '../lib/constants';
import { formatBytes, formatDateTime, type ByteUnit } from '../lib/format';

interface CleanupDiscoveryScreenProps {
  t: ThemeTokens;
  isDark: boolean;
  unit: ByteUnit;
  scanId: number | null;
  onPreviewCleanup: (paths: string[], category: string) => void;
}

export function CleanupDiscoveryScreen({
  t,
  isDark,
  unit,
  scanId,
  onPreviewCleanup,
}: CleanupDiscoveryScreenProps) {
  const [tab, setTab] = useState<'all' | 'temp' | 'cache' | 'empty_dir'>('all');
  const [candidates, setCandidates] = useState<Candidate[]>([]);
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');

  const load = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const list = await AppAPI.GetCleanupCandidates(scanId || 0, 200);
      setCandidates(list || []);
      setSelected(new Set());
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLoading(false);
    }
  }, [scanId]);

  useEffect(() => {
    load();
  }, [load]);

  const filtered = candidates.filter((c) => tab === 'all' || c.category === tab);
  const selectedItems = candidates.filter((c) => selected.has(c.path));
  const estTotal = selectedItems.reduce((s, i) => s + i.estimatedBytes, 0);

  const toggle = (path: string) =>
    setSelected((prev) => {
      const next = new Set(prev);
      if (next.has(path)) next.delete(path);
      else next.add(path);
      return next;
    });

  return (
    <div className="space-y-4">
      <div className="flex items-start justify-between gap-3">
        <div>
          <h1 className="text-lg font-semibold">Safe Cleanup</h1>
          <p className={`text-xs mt-0.5 ${t.muted}`}>
            Review detected temporary files, app caches, and empty folders. Nothing is deleted until you confirm a preview snapshot.
          </p>
        </div>
        <button
          onClick={load}
          className={`flex items-center gap-1.5 px-3 py-1.5 rounded-lg border text-xs font-medium ${t.card} ${t.hover} cursor-pointer shrink-0`}
        >
          <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} /> Refresh
        </button>
      </div>

      {/* Category Filter Tabs */}
      <div className="flex flex-wrap gap-1.5">
        {(
          [
            ['all', 'All'],
            ['temp', 'Temporary Files'],
            ['cache', 'App Caches'],
            ['empty_dir', 'Empty Folders'],
          ] as const
        ).map(([id, lbl]) => (
          <button
            key={id}
            onClick={() => setTab(id)}
            className={`px-3 py-1.5 rounded-lg text-xs font-medium cursor-pointer border ${
              tab === id ? 'bg-[#22D3EE] text-slate-950 border-[#22D3EE]' : `${t.card} ${t.muted}`
            }`}
          >
            {lbl}
          </button>
        ))}
      </div>

      {error && (
        <div className="p-3 rounded-lg border border-rose-500/30 bg-rose-500/10 text-xs text-rose-400">
          {error}
        </div>
      )}

      {/* Candidate List */}
      <div className="space-y-2">
        {filtered.length === 0 ? (
          <div className={`rounded-xl border p-10 text-center text-xs ${t.card} ${t.muted}`}>
            {loading ? 'Discovering cleanup candidates...' : 'No cleanup candidates found for this filter.'}
          </div>
        ) : (
          filtered.map((item) => (
            <div
              key={item.path}
              onClick={() => toggle(item.path)}
              className={`rounded-xl border p-3.5 flex items-center justify-between gap-4 ${t.card} ${t.hover} cursor-pointer`}
            >
              <div className="flex items-start gap-3 min-w-0">
                <input
                  type="checkbox"
                  checked={selected.has(item.path)}
                  onChange={() => {}}
                  className="mt-1"
                />
                <div className="min-w-0">
                  <div className="flex items-center gap-2 flex-wrap">
                    <span className="text-xs font-semibold">{item.name}</span>
                    <span
                      className={`text-[10px] px-1.5 py-0.5 rounded font-medium ${
                        item.riskLevel === 'safe'
                          ? 'bg-emerald-500/15 text-emerald-400'
                          : 'bg-amber-500/15 text-amber-400'
                      }`}
                    >
                      {item.riskLevel === 'safe' ? 'Safe' : 'Review'}
                    </span>
                  </div>
                  <div className={`text-[10px] font-mono truncate mt-0.5 ${t.subtle}`}>{item.path}</div>
                  <div className={`text-[11px] mt-1 ${t.muted}`}>{item.reason}</div>
                </div>
              </div>
              <div className="text-right shrink-0">
                <div className="font-mono text-xs font-semibold tabular-nums">
                  {formatBytes(item.estimatedBytes, unit)}
                </div>
                <div className={`text-[10px] font-mono ${t.subtle}`}>
                  {item.itemCount.toLocaleString()} item{item.itemCount === 1 ? '' : 's'}
                </div>
              </div>
            </div>
          ))
        )}
      </div>

      {/* Sticky Action Bar */}
      {selectedItems.length > 0 && (
        <div
          className={`sticky bottom-4 rounded-xl border p-3.5 flex items-center justify-between shadow-2xl ${
            isDark ? 'bg-[#171C2B] border-[#22D3EE]/40' : 'bg-white border-cyan-300'
          }`}
        >
          <div className="text-xs">
            <span className="font-semibold">{selectedItems.length} items selected</span> · Estimated{' '}
            <span className="font-mono text-[#22D3EE] font-semibold">{formatBytes(estTotal, unit)}</span>
          </div>
          <button
            onClick={() =>
              onPreviewCleanup(
                selectedItems.map((i) => i.path),
                tab === 'all' ? 'user_selected' : tab
              )
            }
            className="px-4 py-2 rounded-lg bg-[#22D3EE] hover:bg-[#06B6D4] text-slate-950 text-xs font-semibold cursor-pointer"
          >
            Review & Preview Cleanup
          </button>
        </div>
      )}
    </div>
  );
}

interface CleanupPreviewModalProps {
  t: ThemeTokens;
  isDark: boolean;
  unit: ByteUnit;
  preview: Preview;
  executing: boolean;
  onCancel: () => void;
  onConfirm: (permanent: boolean) => void;
}

export function CleanupPreviewModal({
  t,
  isDark,
  unit,
  preview,
  executing,
  onCancel,
  onConfirm,
}: CleanupPreviewModalProps) {
  const [method, setMethod] = useState<'trash' | 'permanent'>('trash');
  const [confirmed, setConfirmed] = useState(false);
  const [secondsLeft, setSecondsLeft] = useState(() =>
    Math.max(0, Math.floor((new Date(preview.expiresAt).getTime() - Date.now()) / 1000))
  );

  useEffect(() => {
    const tick = () => {
      setSecondsLeft(Math.max(0, Math.floor((new Date(preview.expiresAt).getTime() - Date.now()) / 1000)));
    };
    tick();
    const id = setInterval(tick, 1000);
    return () => clearInterval(id);
  }, [preview.expiresAt]);

  const mins = String(Math.floor(secondsLeft / 60)).padStart(2, '0');
  const secs = String(secondsLeft % 60).padStart(2, '0');
  const isPerm = method === 'permanent';
  const expired = secondsLeft <= 0;
  const accepted = preview.items || [];
  const rejected = preview.rejected || [];
  const canConfirm = confirmed && !expired && !executing && accepted.length > 0;

  return (
    <div className="fixed inset-0 z-50 bg-black/70 backdrop-blur-sm flex items-center justify-center p-4">
      <div
        className={`w-full max-w-xl rounded-2xl border shadow-2xl overflow-hidden ${
          isDark ? 'bg-[#101420] border-white/10' : 'bg-white border-slate-200'
        }`}
      >
        {/* Header */}
        <div className={`px-5 py-4 border-b flex items-center justify-between ${t.border}`}>
          <div className="flex items-center gap-2.5">
            <ShieldAlert className={`w-5 h-5 ${isPerm ? 'text-rose-400' : 'text-amber-400'}`} />
            <div>
              <h2 className="text-sm font-semibold">Confirm Cleanup Preview</h2>
              <p className={`text-[11px] ${t.subtle}`}>
                Snapshot locked to protect against concurrent changes.
              </p>
            </div>
          </div>
          <span
            className={`font-mono text-xs px-2.5 py-1 rounded-full tabular-nums ${
              expired ? 'bg-rose-500/15 text-rose-400' : 'bg-amber-500/15 text-amber-400'
            }`}
          >
            {expired ? 'Expired' : `Expires ${mins}:${secs}`}
          </span>
        </div>

        <div className="p-5 space-y-4 max-h-[68vh] overflow-y-auto">
          {/* Accepted Targets */}
          <div>
            <div className="text-xs font-semibold mb-2">
              Accepted Targets ({accepted.length}) ·{' '}
              <span className="font-mono text-[#22D3EE]">{formatBytes(preview.estimatedBytes, unit)}</span>
            </div>
            {accepted.length === 0 ? (
              <div className={`p-3 rounded-lg border text-xs ${t.elevated} ${t.subtle}`}>
                No valid targets remained after safety checks.
              </div>
            ) : (
              <div className={`rounded-lg border divide-y divide-white/[0.05] max-h-36 overflow-y-auto ${t.elevated}`}>
                {accepted.map((item) => (
                  <div key={item.absPath} className="px-3 py-2 flex items-center justify-between text-xs gap-2">
                    <span title={item.absPath} className="truncate font-mono text-[11px]">
                      {item.absPath}
                    </span>
                    <span className="font-mono text-[11px] tabular-nums shrink-0">
                      {formatBytes(item.estimatedBytes, unit)}
                    </span>
                  </div>
                ))}
              </div>
            )}
          </div>

          {/* Rejected / Protected */}
          {rejected.length > 0 && (
            <div className="rounded-lg border border-rose-500/30 bg-rose-500/10 p-3">
              <div className="text-[11px] font-semibold text-rose-400 mb-1">
                Protected Targets Blocked ({rejected.length})
              </div>
              {rejected.map((r, i) => (
                <div key={i} className="text-[11px] font-mono text-rose-300/90 break-all">
                  {r.path} — {r.reason}
                </div>
              ))}
            </div>
          )}

          {/* Removal Method */}
          <div className="space-y-2">
            <div className="text-xs font-semibold">Removal Method</div>
            <label
              className={`flex items-start gap-3 p-3 rounded-xl border cursor-pointer ${
                !isPerm ? 'border-[#22D3EE] bg-[#22D3EE]/8' : t.border
              }`}
            >
              <input
                type="radio"
                checked={!isPerm}
                onChange={() => setMethod('trash')}
                className="mt-0.5"
              />
              <div className="text-xs">
                <div className="font-semibold">Move to Trash / Recycle Bin (Recommended)</div>
                <div className={t.muted}>
                  Reversible. Space is freed once you empty your OS Trash / Recycle Bin.
                </div>
              </div>
            </label>
            <label
              className={`flex items-start gap-3 p-3 rounded-xl border cursor-pointer ${
                isPerm ? 'border-rose-500 bg-rose-500/10' : t.border
              }`}
            >
              <input
                type="radio"
                checked={isPerm}
                onChange={() => setMethod('permanent')}
                className="mt-0.5"
              />
              <div className="text-xs">
                <div className="font-semibold text-rose-400">Delete Permanently</div>
                <div className={t.muted}>
                  Irreversible. Files bypass Trash and cannot be restored.
                </div>
              </div>
            </label>
          </div>

          {/* Mandatory Checkbox */}
          <label className={`flex items-center gap-2.5 p-3 rounded-lg border text-xs cursor-pointer ${t.elevated}`}>
            <input
              type="checkbox"
              checked={confirmed}
              onChange={(e) => setConfirmed(e.target.checked)}
            />
            <span>I have reviewed these items and confirm I want to proceed.</span>
          </label>
        </div>

        {/* Footer */}
        <div className={`px-5 py-3.5 border-t flex items-center justify-end gap-2 ${t.border}`}>
          <button
            onClick={onCancel}
            className={`px-4 py-2 rounded-lg border text-xs font-medium ${t.elevated} cursor-pointer`}
          >
            Cancel
          </button>
          <button
            disabled={!canConfirm}
            onClick={() => onConfirm(isPerm)}
            className={`px-4 py-2 rounded-lg text-xs font-semibold transition-colors ${
              !canConfirm
                ? 'bg-white/10 text-slate-500 cursor-not-allowed'
                : isPerm
                ? 'bg-rose-500 hover:bg-rose-600 text-white cursor-pointer'
                : 'bg-[#22D3EE] hover:bg-[#06B6D4] text-slate-950 cursor-pointer'
            }`}
          >
            {executing
              ? 'Processing...'
              : isPerm
              ? `Permanently Delete ${accepted.length} Item${accepted.length === 1 ? '' : 's'}`
              : `Move ${accepted.length} Item${accepted.length === 1 ? '' : 's'} to Trash`}
          </button>
        </div>
      </div>
    </div>
  );
}

interface CleanupResultScreenProps {
  t: ThemeTokens;
  unit: ByteUnit;
  result: CleanupResult | null;
  onViewHistory: () => void;
  onDone: () => void;
}

export function CleanupResultScreen({
  t,
  unit,
  result,
  onViewHistory,
  onDone,
}: CleanupResultScreenProps) {
  if (!result) {
    return (
      <div className={`rounded-xl border p-10 text-center text-xs ${t.card} ${t.muted}`}>
        No recent cleanup result.
      </div>
    );
  }
  const items = result.items || [];
  const usedTrash = items.some((i) => i.usedTrash);

  return (
    <div className="max-w-3xl mx-auto space-y-5">
      <div
        className={`rounded-2xl border p-5 flex items-center justify-between gap-4 ${
          result.status === 'completed'
            ? 'border-emerald-500/30 bg-emerald-500/10'
            : result.status === 'partial'
            ? 'border-amber-500/30 bg-amber-500/10'
            : 'border-rose-500/30 bg-rose-500/10'
        }`}
      >
        <div className="flex items-center gap-3">
          {result.status === 'completed' ? (
            <CheckCircle2 className="w-6 h-6 text-emerald-400" />
          ) : (
            <AlertTriangle className="w-6 h-6 text-amber-400" />
          )}
          <div>
            <h1 className="text-base font-semibold capitalize">Cleanup {result.status}</h1>
            <p className="text-xs opacity-85">{formatDateTime(new Date().toISOString())}</p>
          </div>
        </div>
        <div className="flex gap-2">
          <button
            onClick={onViewHistory}
            className={`px-3 py-1.5 rounded-lg border text-xs font-medium ${t.card} cursor-pointer`}
          >
            View Cleanup History
          </button>
          <button
            onClick={onDone}
            className="px-3 py-1.5 rounded-lg bg-[#22D3EE] text-slate-950 text-xs font-semibold cursor-pointer"
          >
            Done
          </button>
        </div>
      </div>

      {/* 3 Honest Stat Cards */}
      <div className="grid grid-cols-3 gap-3">
        {[
          ['Succeeded', result.succeededCount, 'text-emerald-400'],
          ['Skipped', result.skippedCount, 'text-amber-400'],
          ['Failed', result.failedCount, 'text-rose-400'],
        ].map(([lbl, val, cls]) => (
          <div key={lbl as string} className={`rounded-xl border p-4 ${t.card}`}>
            <div className={`text-[11px] ${t.muted}`}>{lbl}</div>
            <div className={`text-2xl font-mono font-semibold tabular-nums mt-1 ${cls}`}>{val}</div>
          </div>
        ))}
      </div>

      {/* Honest Space Recovery Card */}
      <div className={`rounded-xl border p-4 ${t.card}`}>
        <div className="text-xs font-semibold mb-1">Honest Space Recovery</div>
        {usedTrash || !result.recoveryMeasured ? (
          <p className={`text-xs ${t.muted}`}>
            Moved to Trash / Recycle Bin (or unmeasured) — empty Trash to reclaim{' '}
            <span className="font-mono text-amber-400">~{formatBytes(result.estimatedBytes, unit)}</span>. (Not counted as confirmed recovered disk space yet.)
          </p>
        ) : (
          <p className={`text-xs ${t.muted}`}>
            Confirmed recovered bytes (measured):{' '}
            <span className="font-mono text-emerald-400 font-semibold">
              {formatBytes(result.recoveredBytes, unit)}
            </span>
          </p>
        )}
      </div>

      {/* Per-Item Status Table */}
      <div className={`rounded-xl border overflow-hidden ${t.card}`}>
        <div className={`px-4 py-2.5 border-b text-xs font-semibold ${t.border}`}>Item Results</div>
        <div className="divide-y divide-white/[0.05]">
          {items.map((it) => (
            <div key={it.absPath} className="px-4 py-2.5 flex items-center justify-between gap-3 text-xs">
              <div className="min-w-0">
                <div className="font-mono text-[11px] truncate">{it.absPath}</div>
                <div className={`text-[10px] ${it.status === 'skipped' ? 'text-amber-400' : it.status === 'failed' ? 'text-rose-400' : t.subtle}`}>
                  {it.errorMessage || (it.usedTrash ? 'Moved to OS Trash / Recycle Bin' : 'Removed')}
                </div>
              </div>
              <span
                className={`text-[10px] px-2 py-0.5 rounded-full font-medium capitalize shrink-0 ${
                  it.status === 'succeeded'
                    ? 'bg-emerald-500/15 text-emerald-400'
                    : it.status === 'skipped'
                    ? 'bg-amber-500/15 text-amber-400'
                    : 'bg-rose-500/15 text-rose-400'
                }`}
              >
                {it.status}
              </span>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}
