import React, { useState } from 'react';
import { AlertCircle, CloudOff, Disc, HardDrive, RefreshCw, Usb } from 'lucide-react';
import type { DriveInfo } from '../../bindings/storage-pilot/internal/drives/models.js';
import type { ThemeTokens } from '../lib/constants';
import { formatBytes, type ByteUnit } from '../lib/format';

interface DrivesScreenProps {
  t: ThemeTokens;
  isDark: boolean;
  unit: ByteUnit;
  drives: DriveInfo[];
  onRefresh: () => void;
  onStartScan: (path: string) => void;
}

export function DrivesScreen({ t, isDark, unit, drives, onRefresh, onStartScan }: DrivesScreenProps) {
  const [customPath, setCustomPath] = useState('');
  const [pathError, setPathError] = useState('');

  const handleCustomScan = (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = customPath.trim();
    if (!trimmed) return setPathError('Please enter a directory path to scan.');
    setPathError('');
    onStartScan(trimmed);
  };

  return (
    <div className="space-y-5">
      <div className="flex items-center justify-between gap-3">
        <div>
          <h1 className="text-lg font-semibold">Drives & Volumes</h1>
          <p className={`text-xs mt-0.5 ${t.muted}`}>Detected local, removable, optical, and network volumes.</p>
        </div>
        <button
          onClick={onRefresh}
          className={`flex items-center gap-1.5 px-3 py-1.5 rounded-lg border text-xs font-medium ${t.card} ${t.hover} cursor-pointer`}
        >
          <RefreshCw className="w-3.5 h-3.5" /> Refresh
        </button>
      </div>

      {/* Scan Custom Folder */}
      <form onSubmit={handleCustomScan} className={`rounded-xl border p-4 ${t.card}`}>
        <label className="text-xs font-semibold block mb-2">Scan Custom Folder</label>
        <div className="flex flex-col sm:flex-row gap-2">
          <input
            value={customPath}
            onChange={(e) => {
              setCustomPath(e.target.value);
              setPathError('');
            }}
            placeholder="C:\Users\name\Downloads or /Users/name/Developer"
            className={`flex-1 px-3 py-2 rounded-lg border text-xs font-mono outline-none ${t.input}`}
          />
          <button
            type="submit"
            className="px-4 py-2 rounded-lg bg-[#22D3EE] text-slate-950 text-xs font-semibold cursor-pointer shrink-0"
          >
            Scan Folder
          </button>
        </div>
        {pathError && (
          <div className="mt-2 text-xs text-rose-400 flex items-center gap-1.5">
            <AlertCircle className="w-3.5 h-3.5" />
            {pathError}
          </div>
        )}
      </form>

      {/* Volumes Grid */}
      {drives.length === 0 ? (
        <div className={`rounded-xl border p-10 text-center text-xs ${t.card} ${t.muted}`}>
          No drives detected. Click Refresh to retry enumeration.
        </div>
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
          {drives.map((d) => {
            const pct = d.totalBytes > 0 ? Math.min(100, Math.round((d.usedBytes / d.totalBytes) * 100)) : 0;
            const TypeIcon =
              d.driveType === 'removable'
                ? Usb
                : d.driveType === 'remote'
                ? CloudOff
                : d.driveType === 'optical'
                ? Disc
                : HardDrive;
            return (
              <div
                key={d.mountPoint}
                className={`rounded-xl border p-4 ${t.card} ${!d.accessible ? 'opacity-75' : ''}`}
              >
                <div className="flex items-start justify-between gap-2">
                  <div className="flex items-center gap-2.5 min-w-0">
                    <div className={`p-2 rounded-lg ${t.elevated}`}>
                      <TypeIcon className={`w-4 h-4 ${d.accessible ? 'text-[#22D3EE]' : 'text-amber-400'}`} />
                    </div>
                    <div className="min-w-0">
                      <div className="text-sm font-semibold truncate">
                        {d.name}
                        {d.volumeName && (
                          <span className={`font-normal text-xs ${t.subtle}`}> ({d.volumeName})</span>
                        )}
                      </div>
                      <div className={`text-[11px] font-mono truncate ${t.subtle}`}>{d.mountPoint}</div>
                    </div>
                  </div>
                  <div className="flex items-center gap-1.5 shrink-0">
                    {d.fileSystem && (
                      <span className={`font-mono text-[10px] px-1.5 py-0.5 rounded ${t.badgeBg}`}>
                        {d.fileSystem}
                      </span>
                    )}
                    {d.readOnly && (
                      <span className="text-[10px] px-1.5 py-0.5 rounded bg-amber-500/15 text-amber-400">
                        Read-Only
                      </span>
                    )}
                    {!d.accessible && (
                      <span className="text-[10px] px-1.5 py-0.5 rounded bg-rose-500/15 text-rose-400">
                        Offline
                      </span>
                    )}
                  </div>
                </div>

                <div className={`mt-4 h-2 rounded-full overflow-hidden ${isDark ? 'bg-white/[0.08]' : 'bg-slate-200'}`}>
                  <div className="h-full rounded-full bg-[#22D3EE]" style={{ width: `${pct}%` }} />
                </div>
                <div className="mt-2 grid grid-cols-3 text-[11px] font-mono tabular-nums">
                  <div>
                    <span className={t.subtle}>Used: </span>
                    {formatBytes(d.usedBytes, unit)}
                  </div>
                  <div title={`Available to user: ${formatBytes(d.freeBytesAvailable, unit)}`}>
                    <span className={t.subtle}>Free: </span>
                    {formatBytes(d.freeBytes, unit)}
                  </div>
                  <div className="text-right">
                    <span className={t.subtle}>Total: </span>
                    {formatBytes(d.totalBytes, unit)}
                  </div>
                </div>

                <div className="mt-3 flex justify-end">
                  <button
                    disabled={!d.accessible}
                    onClick={() => onStartScan(d.mountPoint)}
                    title={!d.accessible ? 'Volume is offline or unready' : 'Start filesystem scan'}
                    className={`px-3 py-1.5 rounded-lg text-xs font-semibold ${
                      d.accessible
                        ? 'bg-[#22D3EE] text-slate-950 cursor-pointer'
                        : 'bg-white/10 text-slate-500 cursor-not-allowed'
                    }`}
                  >
                    {d.accessible ? 'Scan Volume' : 'Unavailable'}
                  </button>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
