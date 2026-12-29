import { useState } from 'react';
import { AlertTriangle, CheckCircle2, ChevronDown, ChevronRight, XCircle } from 'lucide-react';
import type { Progress as ScanProgressData, ScanResult } from '../../bindings/storage-pilot/internal/scanner/models.js';
import type { ScanRecord } from '../../bindings/storage-pilot/internal/store/models.js';
import type { ThemeTokens } from '../lib/constants';
import { formatBytes, type ByteUnit } from '../lib/format';

export interface LiveScanState {
  running: boolean;
  cancelling: boolean;
  status: 'idle' | 'running' | 'completed' | 'cancelled' | 'failed';
  scanId: number;
  targetPath: string;
  progress: ScanProgressData | null;
  lastResult: ScanResult | null;
  errorMessage: string;
}

interface ScanProgressScreenProps {
  t: ThemeTokens;
  isDark: boolean;
  unit: ByteUnit;
  liveScan: LiveScanState;
  activeScan: ScanRecord | null;
  onCancel: () => void;
  onRestart: () => void;
  onNavigate: (screen: string) => void;
}

export function ScanProgressScreen({
  t,
  isDark,
  unit,
  liveScan,
  activeScan,
  onCancel,
  onRestart,
  onNavigate,
}: ScanProgressScreenProps) {
  const [errorsOpen, setErrorsOpen] = useState(false);

  const status = liveScan.running
    ? 'running'
    : liveScan.status !== 'idle'
    ? liveScan.status
    : activeScan?.status || 'idle';

  const bytesFound = liveScan.progress?.totalBytes ?? liveScan.lastResult?.totalBytes ?? activeScan?.totalBytes ?? 0;
  const filesFound = liveScan.progress?.totalFiles ?? liveScan.lastResult?.totalFiles ?? activeScan?.totalFiles ?? 0;
  const dirsFound = liveScan.progress?.totalDirs ?? liveScan.lastResult?.totalDirs ?? activeScan?.totalDirs ?? 0;
  const failedCount = liveScan.progress?.failedPaths ?? liveScan.lastResult?.failedPaths ?? activeScan?.errorCount ?? 0;
  const currentPath =
    liveScan.progress?.currentPath || liveScan.lastResult?.rootPath || liveScan.targetPath || activeScan?.rootPath || '';
  const errorSamples = liveScan.lastResult?.errors || [];

  return (
    <div className="max-w-3xl mx-auto space-y-5">
      <div>
        <h1 className="text-lg font-semibold">Live Scan Progress</h1>
        <p className={`text-xs mt-0.5 font-mono ${t.muted}`}>
          {liveScan.targetPath || activeScan?.rootPath || '—'}
        </p>
      </div>

      {/* Status Banner */}
      {!liveScan.running && status === 'completed' && (
        <div className="rounded-xl border border-emerald-500/30 bg-emerald-500/10 p-4 flex items-center justify-between gap-3">
          <div className="flex items-center gap-2.5 text-emerald-400">
            <CheckCircle2 className="w-5 h-5 shrink-0" />
            <div>
              <div className="text-sm font-semibold">Scan Completed</div>
              <div className="text-xs opacity-85">All accessible folders indexed locally into SQLite.</div>
            </div>
          </div>
          <button
            onClick={() => onNavigate('explorer')}
            className="px-3 py-1.5 rounded-lg bg-emerald-500 text-slate-950 text-xs font-semibold cursor-pointer"
          >
            Open Explorer
          </button>
        </div>
      )}

      {!liveScan.running && status === 'cancelled' && (
        <div className="rounded-xl border border-amber-500/30 bg-amber-500/10 p-4 flex items-center justify-between gap-3">
          <div className="flex items-center gap-2.5 text-amber-400">
            <AlertTriangle className="w-5 h-5 shrink-0" />
            <div>
              <div className="text-sm font-semibold">Partial Scan Saved</div>
              <div className="text-xs opacity-85">Safe to browse scanned folders.</div>
            </div>
          </div>
          <button
            onClick={() => onNavigate('explorer')}
            className="px-3 py-1.5 rounded-lg bg-amber-500 text-slate-950 text-xs font-semibold cursor-pointer"
          >
            Browse Partial Index
          </button>
        </div>
      )}

      {!liveScan.running && status === 'failed' && (
        <div className="rounded-xl border border-rose-500/30 bg-rose-500/10 p-4 flex items-center gap-2.5 text-rose-400">
          <XCircle className="w-5 h-5 shrink-0" />
          <div>
            <div className="text-sm font-semibold">Scan Failed</div>
            <div className="text-xs opacity-90">{liveScan.errorMessage || activeScan?.errorMessage || 'Unable to complete scan.'}</div>
          </div>
        </div>
      )}

      {/* Progress Card */}
      <div className={`rounded-2xl border p-6 ${t.card}`}>
        <div className="flex items-center justify-between mb-3">
          <span className="text-xs font-medium">
            {liveScan.cancelling
              ? 'Cancelling & saving partial index...'
              : liveScan.running
              ? 'Scanning filesystem...'
              : 'Scan finished'}
          </span>
          <span className="font-mono text-sm font-semibold text-[#22D3EE] tabular-nums">
            {liveScan.running ? `${filesFound.toLocaleString()} files` : status.toUpperCase()}
          </span>
        </div>
        <div className={`h-2.5 rounded-full overflow-hidden ${isDark ? 'bg-white/[0.08]' : 'bg-slate-200'}`}>
          <div
            className={`h-full rounded-full bg-gradient-to-r from-[#22D3EE] to-[#14B8A6] transition-all duration-300 ${
              liveScan.running ? 'w-2/3 animate-pulse' : 'w-full'
            }`}
          />
        </div>

        <div className="grid grid-cols-2 sm:grid-cols-4 gap-3 mt-5">
          {[
            ['Total Bytes', formatBytes(bytesFound, unit)],
            ['Total Files', filesFound.toLocaleString()],
            ['Total Folders', dirsFound.toLocaleString()],
            ['Skipped / Errors', failedCount.toLocaleString()],
          ].map(([lbl, val]) => (
            <div key={lbl} className={`rounded-lg border p-3 ${t.elevated}`}>
              <div className={`text-[10px] ${t.subtle}`}>{lbl}</div>
              <div className="font-mono text-sm font-semibold tabular-nums mt-0.5">{val}</div>
            </div>
          ))}
        </div>

        <div className={`mt-4 p-2.5 rounded-lg border font-mono text-[11px] truncate ${t.elevated} ${t.muted}`}>
          {currentPath || '—'}
        </div>

        <div className="mt-5 flex flex-wrap items-center justify-between gap-2">
          {liveScan.running ? (
            <button
              onClick={onCancel}
              disabled={liveScan.cancelling}
              className="px-4 py-2 rounded-lg bg-rose-500/15 text-rose-400 border border-rose-500/30 text-xs font-semibold hover:bg-rose-500/25 cursor-pointer disabled:opacity-60"
            >
              {liveScan.cancelling ? 'Cancelling...' : 'Cancel Scan'}
            </button>
          ) : (
            <button
              onClick={onRestart}
              disabled={!liveScan.targetPath && !activeScan?.rootPath}
              className="px-4 py-2 rounded-lg bg-[#22D3EE] text-slate-950 text-xs font-semibold cursor-pointer disabled:opacity-50"
            >
              Run Another Scan
            </button>
          )}
          <div className="flex gap-2">
            <button
              onClick={() => onNavigate('duplicates')}
              className={`px-3 py-2 rounded-lg border text-xs ${t.elevated} ${t.hover} cursor-pointer`}
            >
              Find Duplicates
            </button>
            <button
              onClick={() => onNavigate('cleanup')}
              className={`px-3 py-2 rounded-lg border text-xs ${t.elevated} ${t.hover} cursor-pointer`}
            >
              Safe Cleanup
            </button>
          </div>
        </div>
      </div>

      {/* Expandable Access Errors Drawer */}
      <div className={`rounded-xl border overflow-hidden ${t.card}`}>
        <button
          onClick={() => setErrorsOpen((v) => !v)}
          className={`w-full px-4 py-3 flex items-center justify-between text-xs font-medium ${t.hover} cursor-pointer`}
        >
          <span>
            Access Errors ({errorSamples.length} sample{errorSamples.length === 1 ? '' : 's'}
            {failedCount > errorSamples.length ? ` of ${failedCount}` : ''})
          </span>
          {errorsOpen ? <ChevronDown className="w-4 h-4" /> : <ChevronRight className="w-4 h-4" />}
        </button>
        {errorsOpen && (
          <div className={`border-t ${t.border} p-3 space-y-2`}>
            {errorSamples.length === 0 ? (
              <div className={`text-xs ${t.subtle}`}>
                {failedCount > 0
                  ? 'Detailed sample messages are only available for scans run in the current session.'
                  : 'No access errors reported.'}
              </div>
            ) : (
              errorSamples.map((err, i) => (
                <div key={i} className={`p-2 rounded-lg text-[11px] font-mono ${t.elevated} text-rose-300/90 break-all`}>
                  {err}
                </div>
              ))
            )}
          </div>
        )}
      </div>
    </div>
  );
}
