import { useCallback, useEffect, useState } from 'react';
import { Copy, ExternalLink, Trash2 } from 'lucide-react';
import * as AppAPI from '../../bindings/storage-pilot/app/app.js';
import type { EntryRecord, PageInfo } from '../../bindings/storage-pilot/internal/store/models.js';
import { CATEGORIES, getCategoryForExtension, type ThemeTokens } from '../lib/constants';
import { formatBytes, formatDate, parseSizeToBytes, truncateMiddle, type ByteUnit } from '../lib/format';

export interface FileFilterState {
  search: string;
  category: string;
  ext: string;
  minSize: string;
  minUnit: string;
  maxSize: string;
  maxUnit: string;
  dateAfter: string;
  dateBefore: string;
  pathScope: string;
}

interface LargeFilesScreenProps {
  t: ThemeTokens;
  unit: ByteUnit;
  scanId: number | null;
  filter: FileFilterState;
  setFilter: React.Dispatch<React.SetStateAction<FileFilterState>>;
  onReveal: (path: string) => void;
  onCopy: (path: string) => void;
  onPreviewDelete: (item: { id: string; name: string; path: string; size: number }) => void;
}

const PAGE_LIMIT = 50;

export function LargeFilesScreen({
  t,
  unit,
  scanId,
  filter,
  setFilter,
  onReveal,
  onCopy,
  onPreviewDelete,
}: LargeFilesScreenProps) {
  const [sortBy, setSortBy] = useState<'size' | 'name' | 'modified'>('size');
  const [sortOrder, setSortOrder] = useState<'asc' | 'desc'>('desc');
  const [items, setItems] = useState<EntryRecord[]>([]);
  const [page, setPage] = useState<PageInfo>({ limit: PAGE_LIMIT, offset: 0, total: 0, hasMore: false });
  const [showAdvanced, setShowAdvanced] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');

  const runQuery = useCallback(
    async (offset: number) => {
      if (!scanId) return;
      setLoading(true);
      setError('');
      try {
        const res = await AppAPI.QueryFiles({
          scanId,
          minSize: parseSizeToBytes(filter.minSize, filter.minUnit),
          maxSize: parseSizeToBytes(filter.maxSize, filter.maxUnit),
          extension: filter.ext.trim() || undefined,
          category: filter.category && filter.category !== 'all' ? filter.category : undefined,
          nameContains: filter.search.trim() || undefined,
          pathPrefix: filter.pathScope.trim() || undefined,
          modifiedAfter: filter.dateAfter ? new Date(filter.dateAfter).toISOString() : null,
          modifiedBefore: filter.dateBefore ? new Date(filter.dateBefore + 'T23:59:59Z').toISOString() : null,
          sortBy,
          sortOrder,
          limit: PAGE_LIMIT,
          offset,
        });
        setItems(res.items || []);
        setPage(res.page);
      } catch (err) {
        setError(err instanceof Error ? err.message : String(err));
      } finally {
        setLoading(false);
      }
    },
    [scanId, filter, sortBy, sortOrder]
  );

  useEffect(() => {
    const timer = setTimeout(() => {
      runQuery(0);
    }, 150);
    return () => clearTimeout(timer);
  }, [runQuery]);

  const clearFilters = () =>
    setFilter({
      search: '',
      category: 'all',
      ext: '',
      minSize: '',
      minUnit: 'MB',
      maxSize: '',
      maxUnit: 'GB',
      dateAfter: '',
      dateBefore: '',
      pathScope: '',
    });

  const toggleSort = (col: 'size' | 'name' | 'modified') => {
    if (sortBy === col) setSortOrder((d) => (d === 'asc' ? 'desc' : 'asc'));
    else {
      setSortBy(col);
      setSortOrder(col === 'name' ? 'asc' : 'desc');
    }
  };

  if (!scanId) {
    return (
      <div className={`rounded-xl border p-10 text-center text-xs ${t.card} ${t.muted}`}>
        No active scan selected. Run a scan first to search and filter files.
      </div>
    );
  }

  return (
    <div className="space-y-4">
      <div>
        <h1 className="text-lg font-semibold">Large Files & File Finder</h1>
        <p className={`text-xs mt-0.5 ${t.muted}`}>
          Filter across all indexed files by name, category, extension, size, date, or path scope.
        </p>
      </div>

      {/* Filter Toolbar */}
      <div className={`rounded-xl border p-3.5 space-y-3 ${t.card}`}>
        <div className="flex flex-wrap gap-2">
          <input
            value={filter.search}
            onChange={(e) => setFilter((p) => ({ ...p, search: e.target.value }))}
            placeholder="Search filename..."
            className={`flex-1 min-w-[200px] px-3 py-1.5 rounded-lg border text-xs outline-none ${t.input}`}
          />
          <select
            value={filter.category}
            onChange={(e) => setFilter((p) => ({ ...p, category: e.target.value }))}
            className={`px-2.5 py-1.5 rounded-lg border text-xs outline-none ${t.input}`}
          >
            <option value="all">All Categories</option>
            {CATEGORIES.map((c) => (
              <option key={c.id} value={c.id}>
                {c.label}
              </option>
            ))}
          </select>
          <input
            value={filter.ext}
            onChange={(e) => setFilter((p) => ({ ...p, ext: e.target.value }))}
            placeholder="Ext (.mp4)"
            className={`w-28 px-2.5 py-1.5 rounded-lg border text-xs font-mono outline-none ${t.input}`}
          />
          <button
            onClick={() => setShowAdvanced((v) => !v)}
            className={`px-2.5 py-1.5 rounded-lg border text-xs ${t.elevated} ${t.hover} cursor-pointer`}
          >
            {showAdvanced ? 'Less' : 'More filters'}
          </button>
        </div>

        {showAdvanced && (
          <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-2 pt-1">
            <div className="flex gap-1">
              <input
                value={filter.minSize}
                onChange={(e) => setFilter((p) => ({ ...p, minSize: e.target.value }))}
                placeholder="Min size"
                type="number"
                min="0"
                className={`flex-1 min-w-0 px-2.5 py-1.5 rounded-lg border text-xs outline-none ${t.input}`}
              />
              <select
                value={filter.minUnit}
                onChange={(e) => setFilter((p) => ({ ...p, minUnit: e.target.value }))}
                className={`px-2 py-1.5 rounded-lg border text-xs outline-none ${t.input}`}
              >
                <option value="KB">KB</option>
                <option value="MB">MB</option>
                <option value="GB">GB</option>
              </select>
            </div>
            <div className="flex gap-1">
              <input
                value={filter.maxSize}
                onChange={(e) => setFilter((p) => ({ ...p, maxSize: e.target.value }))}
                placeholder="Max size"
                type="number"
                min="0"
                className={`flex-1 min-w-0 px-2.5 py-1.5 rounded-lg border text-xs outline-none ${t.input}`}
              />
              <select
                value={filter.maxUnit}
                onChange={(e) => setFilter((p) => ({ ...p, maxUnit: e.target.value }))}
                className={`px-2 py-1.5 rounded-lg border text-xs outline-none ${t.input}`}
              >
                <option value="KB">KB</option>
                <option value="MB">MB</option>
                <option value="GB">GB</option>
              </select>
            </div>
            <input
              value={filter.pathScope}
              onChange={(e) => setFilter((p) => ({ ...p, pathScope: e.target.value }))}
              placeholder="Path scope prefix"
              className={`px-2.5 py-1.5 rounded-lg border text-xs font-mono outline-none ${t.input}`}
            />
            <div className="flex gap-1">
              <input
                type="date"
                value={filter.dateAfter}
                onChange={(e) => setFilter((p) => ({ ...p, dateAfter: e.target.value }))}
                className={`flex-1 min-w-0 px-2 py-1.5 rounded-lg border text-[11px] outline-none ${t.input}`}
              />
              <input
                type="date"
                value={filter.dateBefore}
                onChange={(e) => setFilter((p) => ({ ...p, dateBefore: e.target.value }))}
                className={`flex-1 min-w-0 px-2 py-1.5 rounded-lg border text-[11px] outline-none ${t.input}`}
              />
            </div>
          </div>
        )}

        <div className="flex flex-wrap gap-1.5">
          {[
            ['> 100 MB', { minSize: '100', minUnit: 'MB' }],
            ['> 1 GB', { minSize: '1', minUnit: 'GB' }],
            ['Videos', { category: 'Videos' }],
            ['Archives', { category: 'Archives' }],
          ].map(([lbl, patch]) => (
            <button
              key={lbl as string}
              onClick={() => setFilter((p) => ({ ...p, ...(patch as Partial<FileFilterState>) }))}
              className={`px-2.5 py-1 rounded-full border text-[11px] font-medium cursor-pointer ${t.elevated} ${t.hover}`}
            >
              {lbl as string}
            </button>
          ))}
          <button
            onClick={clearFilters}
            className="px-2.5 py-1 rounded-full text-[11px] text-[#22D3EE] hover:underline cursor-pointer"
          >
            Clear filters
          </button>
        </div>
      </div>

      {error && (
        <div className="p-3 rounded-lg border border-rose-500/30 bg-rose-500/10 text-xs text-rose-400">
          {error}
        </div>
      )}

      {/* Results Table */}
      <div className={`rounded-xl border overflow-hidden ${t.card}`}>
        {items.length === 0 ? (
          <div className="p-10 text-center text-xs">
            <div className={t.muted}>{loading ? 'Searching...' : 'No files match these filters.'}</div>
            {!loading && (
              <button onClick={clearFilters} className="mt-2 text-[#22D3EE] underline cursor-pointer">
                Clear filters
              </button>
            )}
          </div>
        ) : (
          <>
            <table className="w-full text-xs">
              <thead className={`text-[10px] uppercase tracking-wider border-b ${t.border} ${t.subtle}`}>
                <tr>
                  <th className="text-left px-4 py-2.5 cursor-pointer" onClick={() => toggleSort('name')}>
                    Name ↕
                  </th>
                  <th className="text-left px-3 py-2.5 hidden sm:table-cell">Ext</th>
                  <th className="text-right px-3 py-2.5 cursor-pointer" onClick={() => toggleSort('size')}>
                    Logical Size ↕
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
                {items.map((f) => {
                  const cat = getCategoryForExtension(f.extension);
                  return (
                    <tr key={f.id} className={t.hover}>
                      <td className="px-4 py-2.5">
                        <div className="flex items-center gap-2">
                          <span className="w-2 h-2 rounded-full shrink-0" style={{ backgroundColor: cat.color }} />
                          <span className="font-medium truncate max-w-[260px]">{f.name}</span>
                        </div>
                        <div title={f.absPath} className={`text-[10px] font-mono truncate max-w-[360px] ${t.subtle}`}>
                          {truncateMiddle(f.absPath, 52)}
                        </div>
                      </td>
                      <td className={`px-3 py-2.5 hidden sm:table-cell font-mono ${t.subtle}`}>
                        {f.extension || '—'}
                      </td>
                      <td className="px-3 py-2.5 text-right font-mono tabular-nums font-medium">
                        {formatBytes(f.sizeBytes, unit)}
                      </td>
                      <td className={`px-3 py-2.5 text-right hidden md:table-cell font-mono ${t.subtle}`}>
                        {formatDate(f.modifiedAt)}
                      </td>
                      <td className="px-4 py-2.5 text-right">
                        <div className="inline-flex items-center gap-1">
                          <button
                            onClick={() => onReveal(f.absPath)}
                            title="Reveal"
                            className={`p-1 rounded ${t.muted} hover:text-[#22D3EE] cursor-pointer`}
                          >
                            <ExternalLink className="w-3.5 h-3.5" />
                          </button>
                          <button
                            onClick={() => onCopy(f.absPath)}
                            title="Copy Path"
                            className={`p-1 rounded ${t.muted} hover:text-[#22D3EE] cursor-pointer`}
                          >
                            <Copy className="w-3.5 h-3.5" />
                          </button>
                          <button
                            onClick={() =>
                              onPreviewDelete({
                                id: String(f.id),
                                name: f.name,
                                path: f.absPath,
                                size: f.sizeBytes,
                              })
                            }
                            title="Preview Delete"
                            className={`p-1 rounded ${t.muted} hover:text-rose-400 cursor-pointer`}
                          >
                            <Trash2 className="w-3.5 h-3.5" />
                          </button>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>

            {page.total > page.limit && (
              <div className={`px-4 py-2.5 border-t flex items-center justify-between text-[11px] ${t.border} ${t.muted}`}>
                <span>
                  Showing {page.offset + 1}–{Math.min(page.offset + items.length, page.total)} of{' '}
                  {page.total.toLocaleString()}
                </span>
                <div className="flex gap-1.5">
                  <button
                    disabled={page.offset === 0}
                    onClick={() => runQuery(Math.max(0, page.offset - page.limit))}
                    className={`px-2.5 py-1 rounded border ${t.elevated} disabled:opacity-40 cursor-pointer`}
                  >
                    Prev
                  </button>
                  <button
                    disabled={!page.hasMore}
                    onClick={() => runQuery(page.offset + page.limit)}
                    className={`px-2.5 py-1 rounded border ${t.elevated} disabled:opacity-40 cursor-pointer`}
                  >
                    Next
                  </button>
                </div>
              </div>
            )}
          </>
        )}
      </div>
    </div>
  );
}
