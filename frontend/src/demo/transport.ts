// Demo mode (`npm run demo`): answers every Wails call from fixtures so the
// UI runs in a plain browser with no Go backend. main.ts loads this only when
// vite runs with `--mode demo`, so production builds never include it.
import { setTransport, objectNames } from '@wailsio/runtime';
import methods from 'virtual:demo-methods';
import * as F from './fixtures';

let demoLanes = F.lanes();
let demoConfigText = F.configText;

function demoConfigView() {
  const view = F.configView();
  return { ...view, doc: { ...view.doc, text: demoConfigText } };
}

function setDemoModelState(id: string, state: string) {
  for (const lane of demoLanes.lanes ?? []) {
    const model = lane.models?.find((candidate) => candidate.id === id);
    if (model) {
      model.state = state;
      model.loadStage = state === 'starting' ? 'loading-weights' : state === 'ready' ? 'ready' : '';
      return;
    }
  }
  for (const model of demoLanes.split ?? []) {
    if (model.id === id) {
      model.state = state;
      model.loadStage = state === 'starting' ? 'loading-weights' : state === 'ready' ? 'ready' : '';
      return;
    }
  }
}

const fixtures: Record<string, (...args: any[]) => unknown> = {
  'GPUService.List': () => F.gpus,
  'GPUService.Sample': F.samples,
  'LanesService.Get': () => demoLanes,
  'LanesService.Load': (id: string) => setDemoModelState(id, 'starting'),
  'LanesService.Unload': (id: string) => setDemoModelState(id, 'stopped'),
  'LanesService.Busy': () => [{ id: 'qwen3-30b-a3b', name: 'Qwen3 30B A3B', requests: 1, unknown: false }],
  'LanesService.RunningIDs': () => ['qwen3-30b-a3b', 'gemma-3-12b'],
  'PerfService.Get': F.perf,
  'PowerService.View': () => ({
    available: true, note: '', profiles: {},
    snapshot: { applyAutomatically: false, applied: [], devices: [
      { identity: { name: 'NVIDIA GeForce RTX 4070 Ti SUPER', uuid: '', pci: '0000:0b:00.0' }, vendor: 'nvidia', currentW: 285, defaultW: 285, minW: 100, maxW: 320, energyAvailable: true, clocksAvailable: true },
    ] },
  }),
  'CatalogService.Get': F.catalog,
  'SupervisorService.Info': F.supervisor,
  'SupervisorService.LlamaSwapInfo': () => ({ path: 'C:\\Packstring\\llama-swap\\llama-swap.exe', installedVersion: 'v279', compatibility: 'tested against v277 and v279', versionWarning: '', backupAvailable: true, managedBy: '', updateAvailable: true, latest: { version: '280', tag: 'v280', url: 'https://github.com/mostlygeek/llama-swap/releases/tag/v280', published: '2026-12-09T00:00:00Z' } }),
  'SupervisorService.CheckLlamaSwap': () => ({ version: '280', tag: 'v280', url: 'https://github.com/mostlygeek/llama-swap/releases/tag/v280', published: '2026-12-09T00:00:00Z' }),
  'SupervisorService.LlamaSwapInstall': () => undefined,
  'SupervisorService.LlamaSwapUpdate': () => undefined,
  'SupervisorService.LlamaSwapRollback': () => undefined,
  'SupervisorService.Logs': () => F.logs().entries?.filter((e) => e.source !== 'model').map((e) => e.text) ?? [],
  'ModelsService.Library': F.library,
  'ModelsService.Backends': F.backends,
  'ModelsService.Downloads': () => [],
  'HistoryService.Get': F.history,
  'HistoryService.Models': () => F.history().models,
  'HistoryService.BodiesEnabled': () => false,
  'LogService.Query': F.logs,
  'LogService.Since': () => ({ entries: [], lastSeq: F.logs().lastSeq }),
  'LogService.Models': () => ['qwen3-30b-a3b', 'gemma-3-12b', 'devstral-small'],
  'LogService.Folder': () => 'C:\\Packstring\\logs',
  'ExploreService.Search': F.repos,
  'ExploreService.SearchFilters': () => ({ task: '', moeOnly: false }),
  'ExploreService.Account': () => ({ signedIn: false, user: '', error: '' }),
  'ExploreService.Downloads': F.exploreDownloads,
  'ExploreService.Detail': F.exploreDetail,
  'ExploreService.Readme': () => F.exploreReadme,
  'ConfigService.Load': demoConfigView,
  'ConfigService.Save': (text: string) => {
    demoConfigText = text;
    return { saved: true, conflict: false, problems: [], backupId: 'demo-backup', view: demoConfigView() };
  },
  'ConfigService.ImportConfig': F.configImport,
  'ConfigService.Validate': () => [],
  'ConfigService.History': () => [],
  'ConfigService.SchemaVersion': () => 'v171',
  'ConfigService.SchemaJSON': () => '{}',
  'ConfigService.Models': () => F.configView().models,
  'ModelsService.ConfigReports': F.configReports,
  'ModelsService.AdoptModel': () => null,
  'InstallerService.Info': () => ({ show: false, installed: true, installedPath: 'C:\\Users\\demo\\AppData\\Local\\Programs\\Packstring\\packstring.exe', createdShortcuts: ['C:\\Users\\demo\\Desktop\\Packstring.lnk'] }),
  'InstallerService.Uninstall': () => ({ quitting: false, kept: ['C:\\Users\\demo\\AppData\\Roaming\\Packstring', 'C:\\Users\\demo\\AppData\\Local\\Packstring'] }),
  'UpdateService.Info': () => ({ enabled: true, available: true, version: 'v0.9.1', releaseUrl: 'https://github.com/Packstring/packstring-llama-swap-gui/releases/tag/v0.9.1', packageManager: 'Scoop', command: 'scoop update packstring', lastCheckedAt: new Date(Date.now() - 3600_000).toISOString() }),
  'UpdateService.CheckNow': () => ({ enabled: true, available: true, version: 'v0.9.1', releaseUrl: 'https://github.com/Packstring/packstring-llama-swap-gui/releases/tag/v0.9.1', packageManager: 'Scoop', command: 'scoop update packstring', lastCheckedAt: new Date().toISOString() }),
  'UpdateService.Dismiss': () => undefined,
  'UpdateService.SetEnabled': (enabled: boolean) => ({ enabled, available: enabled, version: 'v0.9.1', releaseUrl: 'https://github.com/Packstring/packstring-llama-swap-gui/releases/tag/v0.9.1', packageManager: 'Scoop', command: 'scoop update packstring', lastCheckedAt: new Date().toISOString() }),
  'RemoteHostsService.List': () => [{ id: 'workstation', label: 'Workstation', sshHost: 'workstation', address: 'workstation.local' }],
  'RemoteHostsService.Snapshot': F.remoteSnapshot,
  'UIService.Zoom': () => Number(localStorage.getItem('packstring-demo-zoom') ?? '1'),
  'UIService.ZoomBy': (steps: number) => {
    const current = Number(localStorage.getItem('packstring-demo-zoom') ?? '1');
    const next = steps === 0 ? 1 : Math.max(0.5, Math.min(2, Math.round((current + steps * 0.1) * 10) / 10));
    localStorage.setItem('packstring-demo-zoom', String(next));
    return next;
  },
  'UIService.Version': () => 'v0.9.0-demo',
  'UIService.ReadmeImages': () => true,
  'UIService.Theme': () => localStorage.getItem('packstring-theme') ?? 'system',
  // Stands in for settings.json, which the real UIService writes.
  'UIService.SetTheme': (theme: string) => {
    localStorage.setItem('packstring-theme', theme);
    return theme;
  },
  'LANService.Status': () => ({ running: false, url: '', error: '', usage: [{ keyId: 'k1', label: 'Laptop', day: '2026-12-01', requests: 12, promptTokens: 1200, generatedTokens: 800, models: [{ model: 'qwen', requests: 8, promptTokens: 900, generatedTokens: 600 }, { model: 'embed', requests: 4, promptTokens: 300, generatedTokens: 200 }] }] }),
  'LANService.ListKeys': () => [{ id: 'k1', label: 'Laptop', last4: 'q7Rz', priority: 'normal', maxInFlight: 2, tokensPerDay: 0, requestsPerMinute: 0, concurrentRequests: 0 }],
  'LANService.FirewallStatus': () => true,
  'LANService.FirewallInfo': () => ({ thirdParty: [], program: 'Packstring.exe' }),
  // Sharing stays off so no network addresses show in demo screenshots.
  'SupervisorService.GetSettings': () => ({
    llamaSwapPath: '', configPath: '', listen: '', autoStart: true, restoreLastModels: true, electricityPricePerKWh: 0.22, electricityCurrency: '$',
    lanShare: false, lanAddress: '', lanPort: 8081, lanKeys: [], lanBatchSwaps: true, lanSwapDwellSeconds: 30, lanQueueTimeoutSeconds: 120,
    modelDirs: [], backends: [], skipLMStudio: false, pinnedModels: [], useBenchmarkSelection: true, zoom: 1, showHistoryBodies: false, hfUser: '', hideReadmeImages: false, updateCheckEnabled: true, updateLastCheckedAt: new Date(Date.now() - 3600_000).toISOString(), updateCheckDismissedVersion: '',
  }),
  'LANService.Interfaces': () => [],
  'PresetsService.List': () => [],
  'ProfilesService.List': () => [],
  'ProfilesService.Schedules': () => [],
  'BenchService.Results': () => [],
};

setTransport({
  async call(objectID: number, _method: number, _window: string, args: any) {
    if (objectID !== objectNames.Call || !args) return null;
    const name = (methods as Record<number, string>)[args.methodID];
    const fn = name ? fixtures[name] : undefined;
    if (!fn) {
      if (name) console.debug('demo: no fixture for', name);
      return null;
    }
    return structuredClone(fn(...(args.args ?? [])));
  },
});
