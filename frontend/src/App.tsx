import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Events } from '@wailsio/runtime';
import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  Clock,
  Files,
  FolderOpen,
  FolderX,
  HardDrive,
  History,
  Info,
  Layers,
  LayoutGrid,
  Lock,
  LogOut,
  PanelLeftClose,
  PanelLeftOpen,
  PieChart,
  Plus,
  Search,
  Settings,
  Sparkles,
  WifiOff,
} from 'lucide-react';
import * as AppAPI from '../bindings/storage-pilot/app/app.js';
import {
  AuthState as AuthStateEvent,
  DuplicateProgress as DuplicateProgressEvent,
  ScanProgress as ScanProgressEvent,
} from '../bindings/events/index.js';
import type { State as AuthState } from '../bindings/storage-pilot/internal/auth/models.js';
import type {
  Preview as CleanupPreview,
  Result as CleanupResult,
} from '../bindings/storage-pilot/internal/cleanup/models.js';
import type { DriveInfo } from '../bindings/storage-pilot/internal/drives/models.js';
import type { Progress as DupProgress } from '../bindings/storage-pilot/internal/duplicates/models.js';
import type {
  Progress as ScanProgressData,
  ScanResult,
} from '../bindings/storage-pilot/internal/scanner/models.js';
import type {
  CategoryStat,
  EntryRecord,
  ExtensionStat,
  ScanRecord,
} from '../bindings/storage-pilot/internal/store/models.js';
import { BrandMark } from './components/BrandMark';
import { buildThemeTokens, getCategoryForExtension } from './lib/constants';
import {
  extractErrorMessage,
  formatBytes,
  formatDateTime,
  parseAuthError,
  truncateMiddle,
  type ByteUnit,
} from './lib/format';
import { AuthFlow, type AuthScreenMode } from './screens/AuthFlow';
import { CategoriesScreen } from './screens/CategoriesScreen';
import {
  CleanupDiscoveryScreen,
  CleanupPreviewModal,
  CleanupResultScreen,
} from './screens/CleanupScreens';
import { DrivesScreen } from './screens/DrivesScreen';
import { DuplicatesScreen } from './screens/DuplicatesScreen';
import { EmptyDirsScreen } from './screens/EmptyDirsScreen';
import { CleanupHistoryScreen, ScanHistoryScreen } from './screens/HistoryScreens';
import { LargeFilesScreen, type FileFilterState } from './screens/LargeFilesScreen';
import { OverviewScreen } from './screens/OverviewScreen';
import { ScanProgressScreen, type LiveScanState } from './screens/ScanProgressScreen';
import { SettingsScreen } from './screens/SettingsScreen';
import { StorageExplorerScreen } from './screens/StorageExplorerScreen';

type ScreenId =
  | 'overview'
  | 'drives'
  | 'scan_progress'
  | 'explorer'
  | 'categories'
  | 'large_files'
  | 'empty_dirs'
  | 'duplicates'
  | 'cleanup'
  | 'cleanup_result'
  | 'scan_history'
  | 'cleanup_history'
  | 'settings';

interface ToastState {
  message: string;
  type: 'info' | 'success' | 'warning' | 'error';
  id: number;
}

const DEFAULT_FILTER: FileFilterState = {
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
};

export default function App() {
  // Preferences (persisted in localStorage)
  const [theme, setTheme] = useState<'dark' | 'light' | 'system'>(() => {
    const saved = localStorage.getItem('sp_theme');
    return saved === 'light' || saved === 'system' ? saved : 'dark';
  });
  const [systemPrefersDark, setSystemPrefersDark] = useState(() =>
    typeof window !== 'undefined' ? window.matchMedia('(prefers-color-scheme: dark)').matches : true
  );
  const [unit, setUnit] = useState<ByteUnit>(() =>
    localStorage.getItem('sp_unit') === 'decimal' ? 'decimal' : 'binary'
  );
  const [sidebarCompact, setSidebarCompact] = useState(() =>
    localStorage.getItem('sp_sidebar_compact') === 'true'
  );
  const [defaultDupMinSize, setDefaultDupMinSize] = useState(() =>
    localStorage.getItem('sp_dup_min_size') || '1MB'
  );

  useEffect(() => {
    localStorage.setItem('sp_theme', theme);
  }, [theme]);
  useEffect(() => {
    localStorage.setItem('sp_unit', unit);
  }, [unit]);
  useEffect(() => {
    localStorage.setItem('sp_sidebar_compact', String(sidebarCompact));
  }, [sidebarCompact]);
  useEffect(() => {
    localStorage.setItem('sp_dup_min_size', defaultDupMinSize);
  }, [defaultDupMinSize]);

  useEffect(() => {
    if (typeof window === 'undefined') return;
    const mq = window.matchMedia('(prefers-color-scheme: dark)');
    const handler = (e: MediaQueryListEvent) => setSystemPrefersDark(e.matches);
    mq.addEventListener('change', handler);
    return () => mq.removeEventListener('change', handler);
  }, []);

  const isDark = theme === 'dark' || (theme === 'system' && systemPrefersDark);
  const t = useMemo(() => buildThemeTokens(isDark), [isDark]);

  // Auth State
  const [authMode, setAuthMode] = useState<AuthScreenMode>('splash');
  const [authState, setAuthState] = useState<AuthState>({
    status: 'unauthenticated' as AuthState['status'],
    authenticated: false,
    offline: false,
    configured: true,
  });
  const [authEmail, setAuthEmail] = useState('');
  const [offlineBannerDismissed, setOfflineBannerDismissed] = useState(false);

  // Navigation & Core Workspace State
  const [activeScreen, setActiveScreen] = useState<ScreenId>('overview');
  const [drives, setDrives] = useState<DriveInfo[]>([]);
  const [scans, setScans] = useState<ScanRecord[]>([]);
  const [activeScanId, setActiveScanId] = useState<number | null>(null);
  const [categoryStats, setCategoryStats] = useState<CategoryStat[]>([]);
  const [extensionStats, setExtensionStats] = useState<ExtensionStat[]>([]);
  const [topFiles, setTopFiles] = useState<EntryRecord[]>([]);
  const [reclaimableBytes, setReclaimableBytes] = useState(0);
  const [workspaceLoading, setWorkspaceLoading] = useState(false);
  const [scanDropdownOpen, setScanDropdownOpen] = useState(false);

  // Quick Search (⌘K / Ctrl+K)
  const [quickSearchOpen, setQuickSearchOpen] = useState(false);
  const [quickSearchQuery, setQuickSearchQuery] = useState('');
  const [quickSearchResults, setQuickSearchResults] = useState<EntryRecord[]>([]);

  // Toast
  const [toast, setToast] = useState<ToastState | null>(null);
  const showToast = useCallback((message: string, type: ToastState['type'] = 'info') => {
    const id = Date.now();
    setToast({ message, type, id });
    setTimeout(() => {
      setToast((prev) => (prev && prev.id === id ? null : prev));
    }, 3000);
  }, []);

  // File Filter
  const [fileFilter, setFileFilter] = useState<FileFilterState>(DEFAULT_FILTER);

  // Live Scan State
  const [liveScan, setLiveScan] = useState<LiveScanState>({
    running: false,
    cancelling: false,
    status: 'idle',
    scanId: 0,
    targetPath: '',
    progress: null,
    lastResult: null,
    errorMessage: '',
  });
  const activeRuntimeScanIdRef = useRef<number>(0);

  // Duplicate Scan State
  const [dupRunning, setDupRunning] = useState(false);
  const [dupProgress, setDupProgress] = useState<DupProgress | null>(null);

  // Cleanup Preview Modal & Latest Result
  const [cleanupPreview, setCleanupPreview] = useState<CleanupPreview | null>(null);
  const [cleanupExecuting, setCleanupExecuting] = useState(false);
  const [latestCleanupResult, setLatestCleanupResult] = useState<CleanupResult | null>(null);

  const activeScan = useMemo(
    () => scans.find((s) => s.id === activeScanId) || scans[0] || null,
    [scans, activeScanId]
  );

  // Load workspace data when authenticated
  const refreshDrives = useCallback(async () => {
    try {
      const list = await AppAPI.ListDrives();
      setDrives(list || []);
    } catch (err) {
      showToast(extractErrorMessage(err), 'error');
    }
  }, [showToast]);

  const refreshHistory = useCallback(async (): Promise<ScanRecord[]> => {
    try {
      const page = await AppAPI.GetScanHistory(50, 0);
      const items = page.items || [];
      setScans(items);
      setActiveScanId((prev) => {
        if (prev && items.some((s) => s.id === prev)) return prev;
        return items[0]?.id ?? null;
      });
      return items;
    } catch {
      return [];
    }
  }, []);

  const loadScanDetails = useCallback(async (scanId: number | null) => {
    if (!scanId) {
      setCategoryStats([]);
      setExtensionStats([]);
      setTopFiles([]);
      setReclaimableBytes(0);
      return;
    }
    try {
      const [summary, top, dupPage] = await Promise.all([
        AppAPI.GetScanSummary(scanId),
        AppAPI.GetLargestFiles(scanId, 5),
        AppAPI.GetDuplicateGroups(scanId, 0, 1, 0),
      ]);
      setCategoryStats(summary.categoryStats || []);
      setExtensionStats(summary.extensionStats || []);
      setTopFiles(top || []);
      setReclaimableBytes(dupPage.run?.reclaimableBytes ?? 0);
    } catch {
      // Ignore transient errors when switching scans
    }
  }, []);

  const bootstrapWorkspace = useCallback(async () => {
    setWorkspaceLoading(true);
    try {
      await Promise.all([refreshDrives(), refreshHistory()]);
    } finally {
      setWorkspaceLoading(false);
    }
  }, [refreshDrives, refreshHistory]);

  useEffect(() => {
    if (authState.authenticated) {
      loadScanDetails(activeScan?.id ?? null);
    }
  }, [authState.authenticated, activeScan?.id, loadScanDetails]);

  // Apply AuthState updates
  const applyAuthState = useCallback(
    (st: AuthState) => {
      setAuthState(st);
      if (st.user?.email) setAuthEmail(st.user.email);
      if (!st.configured) {
        setAuthMode('config_missing');
      } else if (st.authenticated) {
        setOfflineBannerDismissed(false);
      } else if (st.status === 'email_verification_required') {
        setAuthMode('verify');
      } else {
        setAuthMode((prev) => (prev === 'signup' || prev === 'forgot' || prev === 'verify' ? prev : 'signin'));
      }
    },
    []
  );

  // Initial session restore
  const restoreInitialSession = useCallback(async () => {
    try {
      const st = await AppAPI.RestoreSession();
      applyAuthState(st);
      if (st.authenticated) {
        await bootstrapWorkspace();
      }
    } catch (err) {
      const parsed = parseAuthError(err);
      if (parsed.code === 'not_configured') {
        setAuthMode('config_missing');
      } else {
        setAuthState((prev) => ({
          ...prev,
          authenticated: false,
          message: parsed.message,
        }));
        setAuthMode('signin');
      }
    }
  }, [applyAuthState, bootstrapWorkspace]);

  useEffect(() => {
    restoreInitialSession();
  }, [restoreInitialSession]);

  // Subscribe to Wails v3 events with safe cleanup
  useEffect(() => {
    const unsubAuth = Events.On(AuthStateEvent, (ev) => {
      if (ev?.data) applyAuthState(ev.data);
    });
    const unsubScan = Events.On(ScanProgressEvent, (ev) => {
      const p = ev?.data as ScanProgressData | undefined;
      if (!p) return;
      if (activeRuntimeScanIdRef.current !== 0 && p.scanId < activeRuntimeScanIdRef.current) {
        return;
      }
      activeRuntimeScanIdRef.current = p.scanId;
      setLiveScan((prev) => ({
        ...prev,
        scanId: p.scanId,
        progress: p,
      }));
    });
    const unsubDup = Events.On(DuplicateProgressEvent, (ev) => {
      const p = ev?.data as DupProgress | undefined;
      if (p) setDupProgress(p);
    });

    return () => {
      unsubAuth();
      unsubScan();
      unsubDup();
    };
  }, [applyAuthState]);

  // Keyboard shortcuts (⌘K / Ctrl+K & Esc)
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        if (authState.authenticated) setQuickSearchOpen((v) => !v);
      }
      if (e.key === 'Escape') {
        setQuickSearchOpen(false);
        setScanDropdownOpen(false);
        setCleanupPreview(null);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [authState.authenticated]);

  // Debounced ⌘K search query
  useEffect(() => {
    if (!quickSearchOpen || !activeScan?.id) {
      setQuickSearchResults([]);
      return;
    }
    const timer = setTimeout(async () => {
      try {
        const res = await AppAPI.QueryFiles({
          scanId: activeScan.id,
          nameContains: quickSearchQuery.trim() || undefined,
          sortBy: 'size',
          sortOrder: 'desc',
          limit: 8,
          offset: 0,
        });
        setQuickSearchResults(res.items || []);
      } catch {
        setQuickSearchResults([]);
      }
    }, 120);
    return () => clearTimeout(timer);
  }, [quickSearchOpen, quickSearchQuery, activeScan?.id]);

  // Actions
  const startNewScan = useCallback(
    async (targetPath: string) => {
      if (!targetPath) return;
      setLiveScan({
        running: true,
        cancelling: false,
        status: 'running',
        scanId: 0,
        targetPath,
        progress: null,
        lastResult: null,
        errorMessage: '',
      });
      setActiveScreen('scan_progress');
      try {
        const res: ScanResult = await AppAPI.ScanPath(targetPath);
        activeRuntimeScanIdRef.current = res.scanId;
        const status = res.canceled ? 'cancelled' : 'completed';
        setLiveScan((prev) => ({
          ...prev,
          running: false,
          cancelling: false,
          status,
          scanId: res.scanId,
          lastResult: res,
          errorMessage: '',
        }));
        await refreshHistory();
        if (res.persistedScanId) {
          setActiveScanId(res.persistedScanId);
          await loadScanDetails(res.persistedScanId);
        }
        showToast(
          res.canceled ? 'Partial scan saved to local SQLite index' : `Scan completed for ${res.rootPath}`,
          res.canceled ? 'warning' : 'success'
        );
      } catch (err) {
        const msg = extractErrorMessage(err);
        setLiveScan((prev) => ({
          ...prev,
          running: false,
          cancelling: false,
          status: 'failed',
          errorMessage: msg,
        }));
        showToast(msg, 'error');
      }
    },
    [refreshHistory, loadScanDetails, showToast]
  );

  const cancelLiveScan = useCallback(async () => {
    setLiveScan((prev) => ({ ...prev, cancelling: true }));
    try {
      await AppAPI.CancelScan();
    } catch (err) {
      showToast(extractErrorMessage(err), 'error');
    }
  }, [showToast]);

  const startDuplicateScan = useCallback(
    async (minSizeBytes: number) => {
      if (!activeScan?.id) return;
      setDupRunning(true);
      setDupProgress(null);
      try {
        const res = await AppAPI.FindDuplicates({ scanId: activeScan.id, minSize: minSizeBytes });
        setReclaimableBytes(res.reclaimableBytes);
        showToast(
          res.canceled
            ? 'Duplicate scan cancelled'
            : `Found ${res.groupCount} duplicate group${res.groupCount === 1 ? '' : 's'}`,
          res.canceled ? 'warning' : 'success'
        );
      } catch (err) {
        showToast(extractErrorMessage(err), 'error');
      } finally {
        setDupRunning(false);
      }
    },
    [activeScan?.id, showToast]
  );

  const cancelDuplicateScan = useCallback(async () => {
    try {
      await AppAPI.CancelDuplicateScan();
    } catch (err) {
      showToast(extractErrorMessage(err), 'error');
    }
  }, [showToast]);

  const openCleanupPreview = useCallback(
    async (paths: string[], category = 'user_selected') => {
      if (paths.length === 0) return;
      try {
        const preview = await AppAPI.GetCleanupPreview(paths, category);
        setCleanupPreview(preview);
      } catch (err) {
        showToast(extractErrorMessage(err), 'error');
      }
    },
    [showToast]
  );

  const confirmCleanup = useCallback(
    async (permanent: boolean) => {
      if (!cleanupPreview) return;
      setCleanupExecuting(true);
      try {
        const res = await AppAPI.ConfirmCleanup({
          previewToken: cleanupPreview.token,
          confirmed: true,
          permanent,
        });
        setCleanupPreview(null);
        setLatestCleanupResult(res);
        setActiveScreen('cleanup_result');
        showToast(`Cleanup ${res.status}`, res.status === 'completed' ? 'success' : 'warning');
      } catch (err) {
        showToast(extractErrorMessage(err), 'error');
      } finally {
        setCleanupExecuting(false);
      }
    },
    [cleanupPreview, showToast]
  );

  const handleReveal = useCallback(
    async (path: string) => {
      try {
        await AppAPI.OpenInFileManager(path);
      } catch (err) {
        showToast(extractErrorMessage(err), 'error');
      }
    },
    [showToast]
  );

  const handleCopy = useCallback(
    (path: string) => {
      navigator.clipboard?.writeText(path);
      showToast('Path copied to clipboard', 'success');
    },
    [showToast]
  );

  const handleSignOut = useCallback(async () => {
    try {
      const st = await AppAPI.SignOut();
      applyAuthState(st);
      setAuthMode('signin');
      showToast('Signed out. Local scan history remains on this device.', 'info');
    } catch (err) {
      showToast(extractErrorMessage(err), 'error');
    }
  }, [applyAuthState, showToast]);

  const handlePasswordResetFromSettings = useCallback(async () => {
    const targetEmail = authState.user?.email;
    if (!targetEmail) return;
    try {
      await AppAPI.RequestPasswordReset(targetEmail);
      showToast(`Password reset link sent to ${targetEmail}`, 'success');
    } catch (err) {
      showToast(extractErrorMessage(err), 'error');
    }
  }, [authState.user?.email, showToast]);

  const navigateToFilesWithFilter = useCallback((patch: Partial<FileFilterState>) => {
    setFileFilter({ ...DEFAULT_FILTER, ...patch });
    setActiveScreen('large_files');
  }, []);

  // Auth Gate
  if (!authState.authenticated) {
    return (
      <div className={`min-h-screen flex flex-col ${t.canvas} transition-colors duration-200 font-sans`}>
        <AuthFlow
          mode={authMode}
          setMode={setAuthMode}
          email={authEmail}
          setEmail={setAuthEmail}
          authMessage={authState.message}
          t={t}
          onAuthenticated={async (st) => {
            applyAuthState(st);
            await bootstrapWorkspace();
          }}
          onRetryConfig={restoreInitialSession}
        />
        {toast && (
          <div
            className={`fixed bottom-5 right-5 z-50 flex items-center gap-2.5 px-4 py-2.5 rounded-xl border shadow-2xl text-xs font-medium ${
              isDark ? 'bg-[#171C2B] border-white/15 text-slate-100' : 'bg-white border-slate-200 text-slate-900'
            }`}
          >
            <span>{toast.message}</span>
          </div>
        )}
      </div>
    );
  }

  const navGroups: Array<{
    label: string;
    items: Array<{ id: ScreenId; label: string; icon: typeof LayoutGrid }>;
  }> = [
    {
      label: 'Analyze',
      items: [
        { id: 'overview', label: 'Overview', icon: LayoutGrid },
        { id: 'drives', label: 'Drives', icon: HardDrive },
        { id: 'explorer', label: 'Storage Explorer', icon: FolderOpen },
        { id: 'large_files', label: 'Large Files', icon: Files },
        { id: 'categories', label: 'Categories', icon: PieChart },
        { id: 'empty_dirs', label: 'Empty Folders', icon: FolderX },
      ],
    },
    {
      label: 'Optimize',
      items: [
        { id: 'duplicates', label: 'Duplicates', icon: Layers },
        { id: 'cleanup', label: 'Cleanup', icon: Sparkles },
      ],
    },
    {
      label: 'Records',
      items: [
        { id: 'scan_history', label: 'Scan History', icon: History },
        { id: 'cleanup_history', label: 'Cleanup History', icon: Clock },
      ],
    },
  ];

  const userDisplay = authState.user?.email || authEmail || 'User';
  const initials = userDisplay.slice(0, 2).toUpperCase();

  return (
    <div className={`min-h-screen flex ${t.canvas} font-sans transition-colors duration-200 selection:bg-[#22D3EE]/30`}>
      {/* ================= LEFT SIDEBAR ================= */}
      <aside
        className={`${sidebarCompact ? 'w-[64px]' : 'w-[220px]'} shrink-0 border-r ${t.sidebar} flex flex-col transition-all duration-200 sticky top-0 h-screen z-30`}
      >
        {/* Brand Header */}
        <div
          className={`h-[52px] flex items-center ${
            sidebarCompact ? 'justify-center px-2' : 'justify-between px-4'
          } border-b ${t.border}`}
        >
          <button
            onClick={() => setActiveScreen('overview')}
            className="flex items-center gap-2.5 text-left cursor-pointer group"
          >
            <BrandMark className="w-7 h-7 shrink-0 transition-transform group-hover:scale-105" />
            {!sidebarCompact && (
              <div className="flex flex-col leading-none">
                <span className="text-[14px] font-semibold tracking-tight">StoragePilot</span>
                <span className={`text-[10px] font-mono ${t.subtle} mt-0.5`}>local-first</span>
              </div>
            )}
          </button>
          {!sidebarCompact && (
            <button
              onClick={() => setSidebarCompact(true)}
              title="Collapse sidebar"
              className={`p-1 rounded-md ${t.muted} ${t.hover} cursor-pointer`}
            >
              <PanelLeftClose className="w-4 h-4" />
            </button>
          )}
        </div>

        {sidebarCompact && (
          <div className="flex justify-center py-2">
            <button
              onClick={() => setSidebarCompact(false)}
              title="Expand sidebar"
              className={`p-1.5 rounded-md ${t.muted} ${t.hover} cursor-pointer`}
            >
              <PanelLeftOpen className="w-4 h-4" />
            </button>
          </div>
        )}

        {/* Nav Groups */}
        <nav className="flex-1 overflow-y-auto px-2 py-3 space-y-4">
          {navGroups.map((group) => (
            <div key={group.label}>
              {!sidebarCompact && (
                <div className={`px-2.5 mb-1.5 text-[10px] font-semibold uppercase tracking-wider ${t.subtle}`}>
                  {group.label}
                </div>
              )}
              <div className="space-y-0.5">
                {group.items.map((item) => {
                  const Icon = item.icon;
                  const active =
                    activeScreen === item.id ||
                    (item.id === 'cleanup' && activeScreen === 'cleanup_result');
                  return (
                    <button
                      key={item.id}
                      onClick={() => setActiveScreen(item.id)}
                      title={sidebarCompact ? item.label : undefined}
                      className={`w-full flex items-center ${
                        sidebarCompact ? 'justify-center px-0' : 'px-2.5'
                      } py-2 rounded-lg text-[13px] font-medium transition-colors cursor-pointer relative ${
                        active
                          ? isDark
                            ? 'bg-[#22D3EE]/12 text-[#22D3EE]'
                            : 'bg-cyan-50 text-cyan-700'
                          : `${t.muted} ${t.hover}`
                      }`}
                    >
                      {active && (
                        <span className="absolute left-0 top-1.5 bottom-1.5 w-[2.5px] rounded-r bg-[#22D3EE]" />
                      )}
                      <Icon className="w-4 h-4 shrink-0" />
                      {!sidebarCompact && <span className="ml-2.5 truncate">{item.label}</span>}
                    </button>
                  );
                })}
              </div>
            </div>
          ))}
        </nav>

        {/* Sidebar Footer */}
        <div className={`border-t ${t.border} p-2.5 space-y-2`}>
          {!sidebarCompact && (
            <div
              className={`flex items-center gap-1.5 px-2 py-1 rounded-md text-[10px] ${
                isDark ? 'bg-emerald-500/10 text-emerald-400' : 'bg-emerald-50 text-emerald-700'
              }`}
            >
              <Lock className="w-3 h-3 shrink-0" />
              <span className="truncate">100% local · Zero uploads</span>
            </div>
          )}

          <div
            className={`flex items-center ${
              sidebarCompact ? 'flex-col gap-2' : 'justify-between px-1'
            }`}
          >
            <div className="flex items-center gap-2 min-w-0">
              <div className="relative shrink-0">
                <div className="w-7 h-7 rounded-full bg-gradient-to-br from-[#22D3EE] to-[#14B8A6] text-slate-950 font-semibold text-xs flex items-center justify-center">
                  {initials}
                </div>
                <span
                  title={authState.offline ? 'Offline Grace' : 'Online'}
                  className={`absolute -bottom-0.5 -right-0.5 w-2.5 h-2.5 rounded-full border-2 ${
                    isDark ? 'border-[#0C0F18]' : 'border-white'
                  } ${authState.offline ? 'bg-amber-400' : 'bg-emerald-400'}`}
                />
              </div>
              {!sidebarCompact && (
                <div className="min-w-0">
                  <div className="text-[12px] font-medium truncate">{userDisplay.split('@')[0]}</div>
                  <div className={`text-[10px] ${authState.offline ? 'text-amber-400' : t.subtle}`}>
                    {authState.offline ? 'Offline Grace' : 'Online'}
                  </div>
                </div>
              )}
            </div>

            <div className={`flex items-center ${sidebarCompact ? 'flex-col gap-1' : 'gap-0.5'}`}>
              <button
                onClick={() => setActiveScreen('settings')}
                title="Settings & Privacy"
                className={`p-1.5 rounded-md ${
                  activeScreen === 'settings' ? 'text-[#22D3EE]' : t.muted
                } ${t.hover} cursor-pointer`}
              >
                <Settings className="w-3.5 h-3.5" />
              </button>
              <button
                onClick={handleSignOut}
                title="Sign Out"
                className={`p-1.5 rounded-md ${t.muted} hover:text-rose-400 ${t.hover} cursor-pointer`}
              >
                <LogOut className="w-3.5 h-3.5" />
              </button>
            </div>
          </div>
        </div>
      </aside>

      {/* ================= MAIN CONTENT AREA ================= */}
      <div className="flex-1 flex flex-col min-w-0">
        {/* TOP CONTEXT BAR (52px) */}
        <header
          className={`h-[52px] sticky top-0 z-20 backdrop-blur-md border-b ${t.topbar} flex items-center justify-between px-4 gap-3`}
        >
          {/* Active Scan Selector Dropdown */}
          <div className="relative flex items-center gap-2 min-w-0">
            <button
              onClick={() => setScanDropdownOpen((v) => !v)}
              className={`flex items-center gap-2 px-2.5 py-1.5 rounded-lg border text-xs ${t.card} ${t.hover} cursor-pointer max-w-[300px]`}
            >
              <HardDrive className="w-3.5 h-3.5 text-[#22D3EE] shrink-0" />
              <span className="font-mono truncate">{activeScan?.rootPath || 'No scans yet'}</span>
              {activeScan && (
                <span
                  className={`px-1.5 py-0.5 rounded text-[10px] font-medium shrink-0 ${
                    activeScan.status === 'completed'
                      ? 'bg-emerald-500/15 text-emerald-400'
                      : activeScan.status === 'cancelled'
                      ? 'bg-amber-500/15 text-amber-400'
                      : 'bg-rose-500/15 text-rose-400'
                  }`}
                >
                  {activeScan.status}
                </span>
              )}
              <ChevronDown className="w-3.5 h-3.5 opacity-60 shrink-0" />
            </button>

            {scanDropdownOpen && (
              <div
                className={`absolute top-full left-0 mt-1.5 w-[340px] rounded-xl border p-1.5 shadow-2xl z-50 ${
                  isDark ? 'bg-[#171C2B] border-white/10' : 'bg-white border-slate-200'
                }`}
              >
                <div className={`px-2 py-1 text-[10px] font-semibold uppercase tracking-wider ${t.subtle}`}>
                  Switch Active Scan
                </div>
                {scans.length === 0 ? (
                  <div className={`px-2.5 py-3 text-xs ${t.subtle}`}>No persisted scans yet.</div>
                ) : (
                  scans.map((sc) => (
                    <button
                      key={sc.id}
                      onClick={() => {
                        setActiveScanId(sc.id);
                        setScanDropdownOpen(false);
                      }}
                      className={`w-full text-left px-2.5 py-2 rounded-lg flex items-center justify-between gap-2 ${
                        sc.id === activeScanId ? (isDark ? 'bg-[#22D3EE]/10' : 'bg-cyan-50') : t.hover
                      } cursor-pointer`}
                    >
                      <div className="min-w-0">
                        <div className="text-xs font-mono truncate">{sc.rootPath}</div>
                        <div className={`text-[10px] ${t.subtle}`}>{formatDateTime(sc.startedAt)}</div>
                      </div>
                      <div className="flex items-center gap-1.5 shrink-0">
                        <span className="font-mono text-[11px] tabular-nums">
                          {formatBytes(sc.totalBytes, unit)}
                        </span>
                        <span
                          className={`w-1.5 h-1.5 rounded-full ${
                            sc.status === 'completed'
                              ? 'bg-emerald-400'
                              : sc.status === 'cancelled'
                              ? 'bg-amber-400'
                              : 'bg-rose-400'
                          }`}
                        />
                      </div>
                    </button>
                  ))
                )}
              </div>
            )}

            <div
              title="Logical file size shown (may differ from compressed, sparse, cloud-placeholder, or hard-linked disk usage)."
              className={`hidden lg:flex items-center gap-1 text-[11px] ${t.subtle} cursor-help`}
            >
              <Info className="w-3.5 h-3.5" />
            </div>
          </div>

          {/* Right Controls */}
          <div className="flex items-center gap-2 shrink-0">
            {(liveScan.running || dupRunning) && (
              <div
                onClick={() => setActiveScreen(liveScan.running ? 'scan_progress' : 'duplicates')}
                className={`hidden sm:flex items-center gap-2 px-3 py-1.5 rounded-full border text-xs cursor-pointer ${
                  isDark
                    ? 'bg-[#171C2B] border-[#22D3EE]/40 text-cyan-200'
                    : 'bg-cyan-50 border-cyan-300 text-cyan-800'
                }`}
              >
                <span className="w-2 h-2 rounded-full bg-[#22D3EE] animate-pulse" />
                <span className="font-mono tabular-nums truncate max-w-[130px]">
                  {liveScan.running
                    ? `${(liveScan.progress?.totalFiles ?? 0).toLocaleString()} files`
                    : `${dupProgress?.hashedFiles ?? 0} hashed`}
                </span>
                {liveScan.running && (
                  <button
                    onClick={(e) => {
                      e.stopPropagation();
                      cancelLiveScan();
                    }}
                    className="ml-1 px-1.5 py-0.5 rounded bg-rose-500/20 text-rose-400 hover:bg-rose-500/30 text-[10px] font-medium cursor-pointer"
                  >
                    Cancel
                  </button>
                )}
              </div>
            )}

            <button
              onClick={() => setQuickSearchOpen(true)}
              className={`flex items-center gap-2 px-2.5 py-1.5 rounded-lg border text-xs ${t.card} ${t.muted} ${t.hover} cursor-pointer`}
            >
              <Search className="w-3.5 h-3.5" />
              <span className="hidden md:inline">Search files...</span>
              <kbd className={`hidden sm:inline font-mono text-[10px] px-1.5 py-0.5 rounded ${t.badgeBg}`}>
                ⌘K
              </kbd>
            </button>

            <button
              onClick={() =>
                activeScan?.rootPath ? startNewScan(activeScan.rootPath) : setActiveScreen('drives')
              }
              className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-[#22D3EE] hover:bg-[#06B6D4] text-slate-950 text-xs font-semibold transition-colors cursor-pointer shrink-0"
            >
              <Plus className="w-3.5 h-3.5 stroke-[2.5]" />
              <span>New Scan</span>
            </button>
          </div>
        </header>

        {/* OFFLINE GRACE BANNER */}
        {authState.offline && !offlineBannerDismissed && (
          <div className="bg-amber-500/12 border-b border-amber-500/25 px-4 py-2 flex items-center justify-between text-xs text-amber-300">
            <div className="flex items-center gap-2">
              <WifiOff className="w-3.5 h-3.5 shrink-0" />
              <span>
                Offline mode — using your verified session. Local scanning and history remain available.
              </span>
            </div>
            <button
              onClick={() => setOfflineBannerDismissed(true)}
              className="text-[11px] underline opacity-80 hover:opacity-100 cursor-pointer"
            >
              Dismiss
            </button>
          </div>
        )}

        {/* SCREEN ROUTER */}
        <main className="flex-1 p-4 md:p-5 max-w-[1440px] w-full mx-auto">
          {activeScreen === 'overview' && (
            <OverviewScreen
              t={t}
              isDark={isDark}
              unit={unit}
              drives={drives}
              activeScan={activeScan}
              categoryStats={categoryStats}
              topFiles={topFiles}
              reclaimableBytes={reclaimableBytes}
              loading={workspaceLoading}
              onStartScan={startNewScan}
              onFindDuplicates={() => setActiveScreen('duplicates')}
              onCategoryClick={(cat) => navigateToFilesWithFilter({ category: cat })}
              onViewAllFiles={() => navigateToFilesWithFilter({})}
              onReveal={handleReveal}
            />
          )}

          {activeScreen === 'drives' && (
            <DrivesScreen
              t={t}
              isDark={isDark}
              unit={unit}
              drives={drives}
              onRefresh={refreshDrives}
              onStartScan={startNewScan}
            />
          )}

          {activeScreen === 'scan_progress' && (
            <ScanProgressScreen
              t={t}
              isDark={isDark}
              unit={unit}
              liveScan={liveScan}
              activeScan={activeScan}
              onCancel={cancelLiveScan}
              onRestart={() => startNewScan(liveScan.targetPath || activeScan?.rootPath || '')}
              onNavigate={(s) => setActiveScreen(s as ScreenId)}
            />
          )}

          {activeScreen === 'explorer' && (
            <StorageExplorerScreen
              t={t}
              isDark={isDark}
              unit={unit}
              scanId={activeScan?.id ?? null}
              onReveal={handleReveal}
              onCopy={handleCopy}
              onAddToCleanup={(item) => openCleanupPreview([item.path], 'user_selected')}
            />
          )}

          {activeScreen === 'categories' && (
            <CategoriesScreen
              t={t}
              unit={unit}
              categoryStats={categoryStats}
              extensionStats={extensionStats}
              onCategoryClick={(cat) => navigateToFilesWithFilter({ category: cat })}
              onExtClick={(ext) => navigateToFilesWithFilter({ ext })}
            />
          )}

          {activeScreen === 'large_files' && (
            <LargeFilesScreen
              t={t}
              unit={unit}
              scanId={activeScan?.id ?? null}
              filter={fileFilter}
              setFilter={setFileFilter}
              onReveal={handleReveal}
              onCopy={handleCopy}
              onPreviewDelete={(item) => openCleanupPreview([item.path], 'user_selected')}
            />
          )}

          {activeScreen === 'empty_dirs' && (
            <EmptyDirsScreen
              t={t}
              scanId={activeScan?.id ?? null}
              onPreviewCleanup={(items) =>
                openCleanupPreview(
                  items.map((i) => i.path),
                  'empty_dir'
                )
              }
            />
          )}

          {activeScreen === 'duplicates' && (
            <DuplicatesScreen
              t={t}
              isDark={isDark}
              unit={unit}
              scanId={activeScan?.id ?? null}
              defaultMinSize={defaultDupMinSize}
              dupRunning={dupRunning}
              dupProgress={dupProgress}
              onStartDupScan={startDuplicateScan}
              onCancelDupScan={cancelDuplicateScan}
              onReveal={handleReveal}
              onPreviewRemoval={(paths) => openCleanupPreview(paths, 'user_selected')}
            />
          )}

          {activeScreen === 'cleanup' && (
            <CleanupDiscoveryScreen
              t={t}
              isDark={isDark}
              unit={unit}
              scanId={activeScan?.id ?? null}
              onPreviewCleanup={openCleanupPreview}
            />
          )}

          {activeScreen === 'cleanup_result' && (
            <CleanupResultScreen
              t={t}
              unit={unit}
              result={latestCleanupResult}
              onViewHistory={() => setActiveScreen('cleanup_history')}
              onDone={() => setActiveScreen('cleanup')}
            />
          )}

          {activeScreen === 'scan_history' && (
            <ScanHistoryScreen
              t={t}
              isDark={isDark}
              unit={unit}
              scans={scans}
              activeScanId={activeScanId}
              onSelectScan={(id) => {
                setActiveScanId(id);
                setActiveScreen('overview');
              }}
            />
          )}

          {activeScreen === 'cleanup_history' && <CleanupHistoryScreen t={t} unit={unit} />}

          {activeScreen === 'settings' && (
            <SettingsScreen
              t={t}
              theme={theme}
              setTheme={setTheme}
              unit={unit}
              setUnit={setUnit}
              sidebarCompact={sidebarCompact}
              setSidebarCompact={setSidebarCompact}
              defaultDupMinSize={defaultDupMinSize}
              setDefaultDupMinSize={setDefaultDupMinSize}
              authState={authState}
              onPasswordReset={handlePasswordResetFromSettings}
              onSignOut={handleSignOut}
            />
          )}
        </main>
      </div>

      {/* ================= ⌘K QUICK SEARCH MODAL ================= */}
      {quickSearchOpen && (
        <div
          className="fixed inset-0 z-50 bg-black/60 backdrop-blur-sm flex items-start justify-center pt-[12vh] px-4"
          onClick={() => setQuickSearchOpen(false)}
        >
          <div
            className={`w-full max-w-lg rounded-2xl border shadow-2xl overflow-hidden ${
              isDark ? 'bg-[#171C2B] border-white/10' : 'bg-white border-slate-200'
            }`}
            onClick={(e) => e.stopPropagation()}
          >
            <div className={`flex items-center gap-3 px-4 py-3 border-b ${t.border}`}>
              <Search className="w-4 h-4 text-[#22D3EE]" />
              <input
                autoFocus
                value={quickSearchQuery}
                onChange={(e) => setQuickSearchQuery(e.target.value)}
                placeholder="Jump to any filename..."
                className="flex-1 bg-transparent outline-none text-sm"
              />
              <kbd className={`font-mono text-[10px] px-1.5 py-0.5 rounded ${t.badgeBg}`}>ESC</kbd>
            </div>
            <div className="max-h-[320px] overflow-y-auto p-2">
              {quickSearchResults.length === 0 ? (
                <div className={`px-3 py-6 text-center text-xs ${t.subtle}`}>
                  {activeScan ? 'No matching files.' : 'Run a scan first to search files.'}
                </div>
              ) : (
                quickSearchResults.map((f) => {
                  const cat = getCategoryForExtension(f.extension);
                  return (
                    <button
                      key={f.id}
                      onClick={() => {
                        navigateToFilesWithFilter({ search: f.name });
                        setQuickSearchOpen(false);
                        setQuickSearchQuery('');
                      }}
                      className={`w-full flex items-center justify-between gap-3 px-3 py-2 rounded-lg text-left ${t.hover} cursor-pointer`}
                    >
                      <div className="min-w-0">
                        <div className="text-xs font-medium truncate">{f.name}</div>
                        <div className={`text-[10px] font-mono truncate ${t.subtle}`}>
                          {truncateMiddle(f.absPath, 52)}
                        </div>
                      </div>
                      <div className="flex items-center gap-2 shrink-0">
                        <span className="w-2 h-2 rounded-full" style={{ backgroundColor: cat.color }} />
                        <span className="font-mono text-xs tabular-nums">
                          {formatBytes(f.sizeBytes, unit)}
                        </span>
                      </div>
                    </button>
                  );
                })
              )}
            </div>
          </div>
        </div>
      )}

      {/* ================= CLEANUP PREVIEW & CONFIRM MODAL ================= */}
      {cleanupPreview && (
        <CleanupPreviewModal
          t={t}
          isDark={isDark}
          unit={unit}
          preview={cleanupPreview}
          executing={cleanupExecuting}
          onCancel={() => setCleanupPreview(null)}
          onConfirm={confirmCleanup}
        />
      )}

      {/* ================= TOAST ================= */}
      {toast && (
        <div
          className={`fixed bottom-5 right-5 z-50 flex items-center gap-2.5 px-4 py-2.5 rounded-xl border shadow-2xl text-xs font-medium transition-all ${
            isDark ? 'bg-[#171C2B] border-white/15 text-slate-100' : 'bg-white border-slate-200 text-slate-900'
          }`}
        >
          {toast.type === 'success' && <CheckCircle2 className="w-4 h-4 text-emerald-400" />}
          {toast.type === 'warning' && <AlertTriangle className="w-4 h-4 text-amber-400" />}
          {toast.type === 'error' && <AlertTriangle className="w-4 h-4 text-rose-400" />}
          {toast.type === 'info' && <Info className="w-4 h-4 text-[#22D3EE]" />}
          <span>{toast.message}</span>
        </div>
      )}
    </div>
  );
}
