import React, { useCallback, useEffect, useState } from 'react';
import {
  ArrowLeft,
  ChevronRight,
  Copy,
  ExternalLink,
  File,
  Folder,
  LayoutGrid,
  List as ListIcon,
  SquareSplitVertical,
  Trash2,
} from 'lucide-react';
import * as AppAPI from '../../bindings/storage-pilot/app/app.js';
import type { EntryRecord, PageInfo } from '../../bindings/storage-pilot/internal/store/models.js';
import { getCategoryForExtension, type ThemeTokens } from '../lib/constants';
import { formatBytes, formatDate, type ByteUnit } from '../lib/format';

interface StorageExplorerScreenProps {
  t: ThemeTokens;
  isDark: boolean;
  unit: ByteUnit;
  scanId: number | null;
  onReveal: (path: string) => void;
  onCopy: (path: string) => void;
  onAddToCleanup: (item: { id: string; name: string; path: string; size: number }) => void;
}

const PAGE_LIMIT = 100;

export function StorageExplorerScreen({
  t,
  isDark,
  unit,
  scanId,
  onReveal,
  onCopy,
  onAddToCleanup,
}: StorageExplorerScreenProps) {
  const [viewMode, setViewMode] = useState<'list' | 'treemap' | 'split'>('split');
  const [trail, setTrail] = useState<Array<{ id: number | null; name: string }>>([]);
  const [parentEntry, setParentEntry] = useState<EntryRecord | null>(null);
  const [dirs, setDirs] = useState<EntryRecord[]>([]);
  const [files, setFiles] = useState<EntryRecord[]>([]);
  const [page, setPage] = useState<PageInfo>({ limit: PAGE_LIMIT, offset: 0, total: 0, hasMore: false });
  const [sortBy, setSortBy] = useState<'size' | 'name' | 'modified'>('size');
  const [sortOrder, setSortOrder] = useState<'asc' | 'desc'>('desc');
  const [hoveredItem, setHoveredItem] = useState<EntryRecord | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');

  // Reset trail when active scan changes.
  useEffect(() => {
    setTrail([]);
    setParentEntry(null);
    setDirs([]);
    setFiles([]);
    setPage({ limit: PAGE_LIMIT, offset: 0, total: 0, hasMore: false });
  }, [scanId]);

  const currentParentId = trail.length > 0 ? trail[trail.length - 1].id : null;

  const loadChildren = useCallback(
    async (offset: number) => {
      if (!scanId) return;
      setLoading(true);
      setError('');
      try {
        const res = await AppAPI.GetDirectoryChildren({
          scanId,
          parentId: currentParentId,
          limit: PAGE_LIMIT,
          offset,
          sortBy,
          sortOrder,
        });
        setParentEntry(res.parent || null);
        setDirs(res.directories || []);
        setFiles(res.files || []);
        setPage(res.page);
        if (trail.length === 0 && res.parent) {
          setTrail([{ id: res.parent.id, name: res.parent.name || res.parent.absPath }]);
        }
      } catch (err) {
        setError(err instanceof Error ? err.message : String(err));
      } finally {
        setLoading(false);
      }
    },
    [scanId, currentParentId, sortBy, sortOrder, trail.length]
  );

  useEffect(() => {
    loadChildren(0);
  }, [scanId, currentParentId, sortBy, sortOrder]);

  if (!scanId) {
    return (
      <div className={`rounded-xl border p-10 text-center text-xs ${t.card} ${t.muted}`}>
        No active scan selected. Run a scan first to explore folders and treemaps.
      </div>
    );
  }

  const combined = [...dirs, ...files];
  const baseSize = parentEntry?.sizeBytes || combined.reduce((s, c) => s + c.sizeBytes, 0) || 1;

  const drillIn = (node: EntryRecord) => {
    if (node.entryType === 'dir') {
      setTrail((prev) => [...prev, { id: node.id, name: node.name }]);
    }
  };

  const toggleSort = (col: 'size' | 'name' | 'modified') => {
    if (sortBy === col) setSortOrder((o) => (o === 'asc' ? 'desc' : 'asc'));
    else {
      setSortBy(col);
      setSortOrder(col === 'name' ? 'asc' : 'desc');
    }
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-lg font-semibold">Storage Explorer</h1>
          {/* Breadcrumbs */}
          <div className="flex items-center gap-1 mt-1 text-xs font-mono flex-wrap">
            {trail.length > 1 && (
              <button
                onClick={() => setTrail((prev) => prev.slice(0, -1))}
                className={`p-1 rounded ${t.hover} mr-1 cursor-pointer`}
              >
                <ArrowLeft className="w-3.5 h-3.5" />
              </button>
            )}
            {trail.map((node, i) => (
              <React.Fragment key={`${node.id}-${i}`}>
                {i > 0 && <ChevronRight className={`w-3 h-3 ${t.subtle}`} />}
                <button
                  onClick={() => setTrail(trail.slice(0, i + 1))}
                  className={`px-1.5 py-0.5 rounded ${
                    i === trail.length - 1 ? 'text-[#22D3EE] bg-[#22D3EE]/10' : t.muted
                  } cursor-pointer`}
                >
                  {node.name}
                </button>
              </React.Fragment>
            ))}
          </div>
        </div>

        {/* View Mode Switcher */}
        <div className={`flex items-center gap-1 p-1 rounded-lg border ${t.card}`}>
          {(
            [
              ['list', 'List', ListIcon],
              ['treemap', 'Treemap', LayoutGrid],
              ['split', 'Split', SquareSplitVertical],
            ] as const
          ).map(([id, lbl, Icon]) => (
            <button
              key={id}
              onClick={() => setViewMode(id)}
              className={`flex items-center gap-1.5 px-2.5 py-1 rounded-md text-xs font-medium cursor-pointer ${
                viewMode === id ? 'bg-[#22D3EE] text-slate-950' : t.muted
              }`}
            >
              <Icon className="w-3.5 h-3.5" /> {lbl}
            </button>
          ))}
        </div>
      </div>

      {error && (
        <div className="p-3 rounded-lg border border-rose-500/30 bg-rose-500/10 text-xs text-rose-400">
          {error}
        </div>
      )}

      {/* Interactive Proportional Treemap */}
      {(viewMode === 'treemap' || viewMode === 'split') && (
        <div className={`rounded-xl border p-3 relative ${t.card}`}>
          {combined.length === 0 ? (
            <div className={`h-[140px] flex items-center justify-center text-xs ${t.subtle}`}>
              {loading ? 'Loading directory...' : 'This directory is empty.'}
            </div>
          ) : (
            <div className="h-[210px] flex flex-wrap gap-1 overflow-hidden rounded-lg">
              {combined.slice(0, 24).map((item) => {
                const pct = Math.max(6, (item.sizeBytes / baseSize) * 100);
                const cat = getCategoryForExtension(item.extension);
                return (
                  <button
                    key={item.id}
                    onMouseEnter={() => setHoveredItem(item)}
                    onMouseLeave={() => setHoveredItem(null)}
                    onClick={() => drillIn(item)}
                    style={{
                      flexBasis: `${pct}%`,
                      flexGrow: 1,
                      backgroundColor: `${cat.color}28`,
                      borderColor: `${cat.color}80`,
                    }}
                    className="min-w-[80px] rounded-md border p-2 flex flex-col justify-between text-left hover:brightness-125 transition-all cursor-pointer overflow-hidden"
                  >
                    <div className="flex items-center gap-1.5 min-w-0">
                      {item.entryType === 'dir' ? (
                        <Folder className="w-3.5 h-3.5 shrink-0" style={{ color: cat.color }} />
                      ) : (
                        <File className="w-3.5 h-3.5 shrink-0" style={{ color: cat.color }} />
                      )}
                      <span className="text-[11px] font-semibold truncate">{item.name}</span>
                    </div>
                    <div className="font-mono text-[10px] tabular-nums opacity-90">
                      {formatBytes(item.sizeBytes, unit)}
                    </div>
                  </button>
                );
              })}
            </div>
          )}
          {hoveredItem && (
            <div className={`mt-2 px-3 py-1.5 rounded-lg border text-xs flex items-center justify-between ${t.elevated}`}>
              <span className="font-medium truncate">{hoveredItem.name}</span>
              <span className="font-mono tabular-nums text-[#22D3EE]">
                {formatBytes(hoveredItem.sizeBytes, unit)} (
                {((hoveredItem.sizeBytes / baseSize) * 100).toFixed(1)}%)
              </span>
            </div>
          )}
        </div>
      )}

      {/* Paginated Directory / File List */}
      {(viewMode === 'list' || viewMode === 'split') && (
        <div className={`rounded-xl border overflow-hidden ${t.card}`}>
          <table className="w-full text-xs">
            <thead className={`border-b text-[10px] uppercase tracking-wider ${t.border} ${t.subtle}`}>
              <tr>
                <th className="text-left px-4 py-2.5 cursor-pointer" onClick={() => toggleSort('name')}>
                  Name ↕
                </th>
                <th className="text-left px-3 py-2.5 hidden sm:table-cell">Type</th>
                <th className="text-right px-3 py-2.5 cursor-pointer" onClick={() => toggleSort('size')}>
                  Size ↕
                </th>
                <th
                  className="text-right px-3 py-2.5 hidden md:table-cell cursor-pointer"
                  onClick={() => toggleSort('modified')}
                >
                  Modified ↕
                </th>
                <th className="text-right px-4 py-2.5">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-white/[0.04]">
              {combined.length === 0 ? (
                <tr>
                  <td colSpan={5} className={`px-4 py-8 text-center ${t.subtle}`}>
                    {loading ? 'Loading...' : 'No items in this directory.'}
                  </td>
                </tr>
              ) : (
                combined.map((item) => {
                  const pct = Math.min(100, Math.round((item.sizeBytes / baseSize) * 100));
                  const cat = getCategoryForExtension(item.extension);
                  return (
                    <tr key={item.id} className={t.hover}>
                      <td className="px-4 py-2.5">
                        <button
                          onClick={() => drillIn(item)}
                          className={`flex items-center gap-2 text-left ${
                            item.entryType === 'dir' ? 'cursor-pointer' : 'cursor-default'
                          }`}
                        >
                          {item.entryType === 'dir' ? (
                            <Folder className="w-4 h-4 shrink-0" style={{ color: cat.color }} />
                          ) : (
                            <File className="w-4 h-4 shrink-0" style={{ color: cat.color }} />
                          )}
                          <span className="font-medium truncate max-w-[260px]">{item.name}</span>
                          {!item.inspected && (
                            <span className="text-[10px] px-1.5 py-0.5 rounded bg-amber-500/15 text-amber-400">
                              Unreadable
                            </span>
                          )}
                        </button>
                      </td>
                      <td className={`px-3 py-2.5 hidden sm:table-cell font-mono ${t.subtle}`}>
                        {item.entryType === 'dir' ? 'Folder' : item.extension || '—'}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono tabular-nums">
                        <div>{formatBytes(item.sizeBytes, unit)}</div>
                        <div
                          className={`mt-1 h-1 w-20 ml-auto rounded-full overflow-hidden ${
                            isDark ? 'bg-white/[0.08]' : 'bg-slate-200'
                          }`}
                        >
                          <div className="h-full rounded-full" style={{ width: `${pct}%`, backgroundColor: cat.color }} />
                        </div>
                      </td>
                      <td className={`px-3 py-2.5 text-right hidden md:table-cell font-mono ${t.subtle}`}>
                        {formatDate(item.modifiedAt)}
                      </td>
                      <td className="px-4 py-2.5 text-right">
                        <div className="inline-flex items-center gap-1">
                          <button
                            onClick={() => onReveal(item.absPath)}
                            title="Reveal"
                            className={`p-1 rounded ${t.muted} hover:text-[#22D3EE] cursor-pointer`}
                          >
                            <ExternalLink className="w-3.5 h-3.5" />
                          </button>
                          <button
                            onClick={() => onCopy(item.absPath)}
                            title="Copy Path"
                            className={`p-1 rounded ${t.muted} hover:text-[#22D3EE] cursor-pointer`}
                          >
                            <Copy className="w-3.5 h-3.5" />
                          </button>
                          <button
                            onClick={() =>
                              onAddToCleanup({
                                id: String(item.id),
                                name: item.name,
                                path: item.absPath,
                                size: item.sizeBytes,
                              })
                            }
                            title="Add to Cleanup Preview"
                            className={`p-1 rounded ${t.muted} hover:text-rose-400 cursor-pointer`}
                          >
                            <Trash2 className="w-3.5 h-3.5" />
                          </button>
                        </div>
                      </td>
                    </tr>
                  );
                })
              )}
            </tbody>
          </table>

          {page.total > page.limit && (
            <div className={`px-4 py-2.5 border-t flex items-center justify-between text-[11px] ${t.border} ${t.muted}`}>
              <span>
                Showing {page.offset + 1}–{Math.min(page.offset + combined.length, page.total)} of{' '}
                {page.total.toLocaleString()}
              </span>
              <div className="flex gap-1.5">
                <button
                  disabled={page.offset === 0}
                  onClick={() => loadChildren(Math.max(0, page.offset - page.limit))}
                  className={`px-2.5 py-1 rounded border ${t.elevated} disabled:opacity-40 cursor-pointer`}
                >
                  Prev
                </button>
                <button
                  disabled={!page.hasMore}
                  onClick={() => loadChildren(page.offset + page.limit)}
                  className={`px-2.5 py-1 rounded border ${t.elevated} disabled:opacity-40 cursor-pointer`}
                >
                  Next
                </button>
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  );
}
