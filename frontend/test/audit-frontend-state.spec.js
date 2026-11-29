import { flushPromises, mount } from '@vue/test-utils';
import { afterEach, describe, expect, it, vi } from 'vitest';
const ui = vi.hoisted(() => ({ message: { success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() }, dialog: { warning: vi.fn(), info: vi.fn() } }));
vi.mock('naive-ui', async original => ({ ...await original(), useMessage: () => ui.message, useDialog: () => ui.dialog }));
import AppContent from '../src/AppContent.vue';
import DashboardPage from '../src/pages/DashboardPage.vue';
import InstallProgressDialog from '../src/components/InstallProgressDialog.vue';
import { cleanupWailsMocks } from './mocks/wails.js';
import { installSessionHarness } from './composables/installSessionHarness.js';

const nodeTool = { name: 'node', displayName: 'Node.js', category: 'language' };
const goTool = { name: 'go', displayName: 'Go', category: 'language' };
const oldVersion = '20.0.0';
const newVersion = '22.0.0';
let wrapper;
afterEach(() => { wrapper?.unmount(); wrapper = null; cleanupWailsMocks(); vi.clearAllMocks(); window.localStorage.clear(); });
const copy = value => JSON.parse(JSON.stringify(value));
const observe = (id, state) => console.log('R3_OBSERVATION=' + JSON.stringify({ id, ...copy(state) }));
function deferred() { let resolve; let reject; const promise = new Promise((yes, no) => { resolve = yes; reject = no; }); return { promise, resolve, reject }; }
const installed = version => [{ version, active: true }];
const available = version => [{ version, installed: true }];

async function setup(overrides = {}, stubs = {}) {
  window.localStorage.clear();
  const h = installSessionHarness({
    GetBootstrapState: async () => ({ initialized: true, categories: [], stats: { installedTools: [{ ...nodeTool, version: oldVersion }, { ...goTool, version: '1.0.0' }] }, favorites: [nodeTool, goTool] }),
    GetAvailableUpdates: vi.fn(async () => [{ tool: 'node', currentVersion: oldVersion, latestVersion: newVersion }]),
    GetIgnoredTools: async () => [], GetSniffConfig: async () => ({}), SniffServiceStatus: async () => ({}),
    GetMigrationMode: async () => 'junction', ScanLegacyDir: async () => [],
    GetFavorites: vi.fn(async () => [nodeTool, goTool]),
    GetDashboardStats: vi.fn(async () => ({ installedTools: [{ ...nodeTool, version: oldVersion }, { ...goTool, version: '1.0.0' }] })),
    GetInstalledVersions: vi.fn(async name => installed(name === 'go' ? '1.0.0' : oldVersion)),
    GetAvailableVersions: vi.fn(async name => available(name === 'go' ? '1.0.0' : oldVersion)),
    CheckToolDependencies: vi.fn(async () => []),
    PreviewInstall: vi.fn(async () => ({ unverified: false })),
    ...overrides,
  });
  wrapper = mount(AppContent, { shallow: true, global: { renderStubDefaultSlot: true, stubs } });
  await flushPromises();
  return h;
}
function dashboard() { const child = wrapper.findComponent(DashboardPage); expect(child.exists()).toBe(true); return child; }
async function dashboardEvent(event, ...args) { dashboard().vm.$emit(event, ...args); await flushPromises(); }
async function startBatch(h) {
  await dashboardEvent('install-all-updates');
  expect(ui.dialog.warning).toHaveBeenCalledOnce();
  ui.dialog.warning.mock.calls[0][0].onPositiveClick();
  await flushPromises();
  expect(h.app.StartInstall).toHaveBeenCalledTimes(1);
  return h.app.StartInstall.mock.calls[0][0];
}

async function setupF04() {
  let upgraded = false;
  const h = await setup({
    GetAvailableUpdates: vi.fn(async () => upgraded ? [] : [{ tool: 'node', currentVersion: oldVersion, latestVersion: newVersion }]),
    GetDashboardStats: vi.fn(async () => ({ installedTools: [{ ...nodeTool, version: upgraded ? newVersion : oldVersion }] })),
    GetInstalledVersions: vi.fn(async () => upgraded ? [{ version: oldVersion, active: false }, { version: newVersion, active: true }] : installed(oldVersion)),
    GetAvailableVersions: vi.fn(async () => [{ version: newVersion, installed: upgraded }, { version: oldVersion, installed: true }]),
  });
  await dashboardEvent('manage-versions', nodeTool);
  expect(dashboard().props('installedVersions')).toEqual(installed(oldVersion));
  const complete = async spec => { upgraded = true; h.emit(spec.sessionId, { status: 'completed', phase: 'Completed', percent: 100 }); await flushPromises(); };
  return { h, complete };
}

describe('batch version refresh regression', () => {
  it('F04-A batch completion refreshes expanded data', async () => {
    const { h, complete } = await setupF04();
    const spec = await startBatch(h); await complete(spec);
    expect(wrapper.vm.batchActive).toBe(false);
    expect(dashboard().props('stats').installedTools[0].version).toBe(newVersion);
    expect(wrapper.vm.availableUpdates).toEqual([]);
    const state = { summary: dashboard().props('stats').installedTools, installed: dashboard().props('installedVersions'), available: dashboard().props('availableVersions'), queryCount: h.app.GetInstalledVersions.mock.calls.length };
    observe('F04-A', state);
    expect(state.installed).toContainEqual({ version: newVersion, active: true });
    expect(state.available[0].installed).toBe(true);
  });
  it('F04-B control: close/reopen refreshes batch-updated versions', async () => {
    const { h, complete } = await setupF04(); const spec = await startBatch(h); await complete(spec);
    const queriesBeforeReopen = h.app.GetInstalledVersions.mock.calls.length;
    await dashboardEvent('manage-versions', nodeTool); await dashboardEvent('manage-versions', nodeTool);
    observe('F04-B', { installed: dashboard().props('installedVersions'), available: dashboard().props('availableVersions'), queryCount: h.app.GetInstalledVersions.mock.calls.length });
    expect(dashboard().props('installedVersions')).toContainEqual({ version: newVersion, active: true });
    expect(dashboard().props('availableVersions')[0].installed).toBe(true);
    expect(h.app.GetInstalledVersions).toHaveBeenCalledTimes(queriesBeforeReopen + 1);
  });
  it('F04-C control: single install refreshes the expanded manager', async () => {
    const { h, complete } = await setupF04(); await dashboardEvent('install-update', { tool: 'node', latestVersion: newVersion });
    expect(h.app.StartInstall).toHaveBeenCalledTimes(1); await complete(h.app.StartInstall.mock.calls[0][0]);
    observe('F04-C', { installed: dashboard().props('installedVersions'), queryCount: h.app.GetInstalledVersions.mock.calls.length });
    expect(dashboard().props('installedVersions')).toContainEqual({ version: newVersion, active: true });
    expect(dashboard().props('availableVersions')[0].installed).toBe(true);
  });
});

// Each request has its own identity even when tool names repeat. The mock freezes
// the snapshot when the request is made; only delivery order is controlled here.
async function setupDeferredVersions() {
  const queues = { installed: [], available: [] };
  const h = await setup({
    GetInstalledVersions: vi.fn(name => { const d = deferred(); queues.installed.push({ name, ...d }); return d.promise; }),
    GetAvailableVersions: vi.fn(name => { const d = deferred(); queues.available.push({ name, ...d }); return d.promise; }),
  });
  async function settle(index, version) {
    expect(queues.installed[index].name).toBe(queues.available[index].name);
    queues.installed[index].resolve(installed(version)); queues.available[index].resolve(available(version));
    await flushPromises();
  }
  return { h, queues, settle };
}
const panels = [
  { label: 'dashboard', open: tool => wrapper.vm.openDashVersionManager(tool), current: () => wrapper.vm.dashVersionExpanded, installed: () => wrapper.vm.dashInstalledVers, available: () => wrapper.vm.dashAvailableVers },
  { label: 'favorites', open: tool => wrapper.vm.openFavVersionManager(tool), current: () => wrapper.vm.favVersionExpanded, installed: () => wrapper.vm.favInstalledVers, available: () => wrapper.vm.favAvailableVers },
  { label: 'detail', open: tool => wrapper.vm.openDetail(tool), current: () => wrapper.vm.selectedTool?.name, installed: () => wrapper.vm.installedVersions, available: () => wrapper.vm.availableVersions },
];
describe('R3-FE-01 same-tool response generation', () => {
  for (const panel of panels) {
    it(`R3-FE-01-${panel.label}-A: A/B/A reverse delivery`, async () => {
      const { queues, settle } = await setupDeferredVersions();
      const first = panel.open(nodeTool); const middle = panel.open(goTool); const newest = panel.open(nodeTool);
      expect(queues.installed.map(q => q.name)).toEqual(['node', 'go', 'node']);
      await settle(2, newVersion); expect(panel.current()).toBe('node'); expect(panel.installed()).toEqual(installed(newVersion));
      await settle(1, '1.0.0'); expect(panel.installed()).toEqual(installed(newVersion));
      await settle(0, oldVersion); await Promise.all([first, middle, newest]); await flushPromises();
      observe(`R3-FE-01-${panel.label}-A`, { selected: panel.current(), delivered: ['node#2@22', 'go@1', 'node#1@20'], installed: panel.installed(), available: panel.available() });
      expect(panel.current()).toBe('node');
      expect(panel.installed()).toEqual(installed(newVersion));
      expect(panel.available()).toEqual(available(newVersion));
    });
    it(`R3-FE-01-${panel.label}-B control: A/B late A is discarded`, async () => {
      const { settle } = await setupDeferredVersions(); const first = panel.open(nodeTool); const latest = panel.open(goTool);
      await settle(1, '1.0.0'); await settle(0, oldVersion); await Promise.all([first, latest]);
      observe(`R3-FE-01-${panel.label}-B`, { selected: panel.current(), installed: panel.installed() });
      expect(panel.current()).toBe('go'); expect(panel.installed()).toEqual(installed('1.0.0'));
    });
    it(`R3-FE-01-${panel.label}-C control: A/B/A ordered delivery keeps newest A`, async () => {
      const { settle } = await setupDeferredVersions(); const first = panel.open(nodeTool); const middle = panel.open(goTool); const newest = panel.open(nodeTool);
      await settle(0, oldVersion); await settle(1, '1.0.0'); await settle(2, newVersion); await Promise.all([first, middle, newest]);
      observe(`R3-FE-01-${panel.label}-C`, { selected: panel.current(), installed: panel.installed() });
      expect(panel.current()).toBe('node'); expect(panel.installed()).toEqual(installed(newVersion));
    });
  }
});

describe('repair generation failure and close/reopen boundaries', () => {
  for (const panel of panels) {
    it(`${panel.label}: late failure cannot clear newer same-tool data`, async () => {
      const errorLog = vi.spyOn(console, 'error').mockImplementation(() => {});
      try {
        const { queues, settle } = await setupDeferredVersions();
        const old = panel.open(nodeTool); const middle = panel.open(goTool); const newest = panel.open(nodeTool);
        await settle(2, newVersion); await settle(1, '1.0.0');
        queues.installed[0].reject(new Error('late fixture failure'));
        queues.available[0].resolve(available(oldVersion));
        await Promise.all([old, middle, newest]); await flushPromises();
        expect(panel.current()).toBe('node'); expect(panel.installed()).toEqual(installed(newVersion));
      } finally { errorLog.mockRestore(); }
    });
    it(`${panel.label}: close and reopen invalidates the original request`, async () => {
      const { settle } = await setupDeferredVersions();
      const old = panel.open(nodeTool);
      if (panel.label === 'detail') { wrapper.vm.showDrawer = false; await flushPromises(); }
      else await panel.open(nodeTool);
      const newest = panel.open(nodeTool);
      await settle(1, newVersion); await settle(0, oldVersion);
      await Promise.all([old, newest]); await flushPromises();
      expect(panel.current()).toBe('node'); expect(panel.installed()).toEqual(installed(newVersion));
    });
  }
});

// V2: delay GetFavorites, not GetDashboardStats. The real AsyncState must have
// loading=false, and the install modal must be closed before native DOM buttons
// can deliver the user action. No state handler is invoked directly in F08.
const realDashboardStubs = { DashboardPage: false, AsyncState: false, InstallProgressDialog: false, NButton: false, Button: false, BaseWave: false };
function managerButton(tool) {
  const row = dashboard().findAll('.dashboard-installed tbody > tr').find(candidate => candidate.find('th[scope="row"]').exists() && candidate.find('th').text().includes(tool.displayName));
  expect(row, `native dashboard row for ${tool.name}`).toBeTruthy();
  const button = row.get('button');
  expect(button.element.tagName).toBe('BUTTON');
  expect(button.element.disabled).toBe(false);
  return button;
}
async function clickManager(tool) {
  expect(dashboard().props('loading')).toBe(false);
  expect(dashboard().find('.async-state--loading').exists()).toBe(false);
  expect(wrapper.vm.showProgress).toBe(false);
  await managerButton(tool).trigger('click'); await flushPromises();
}
async function startSingleWithDelayedRefresh(status) {
  const gate = deferred();
  const h = await setup({ GetFavorites: vi.fn(() => gate.promise) }, realDashboardStubs);
  await clickManager(nodeTool);
  await dashboard().get('.dashboard-updates tbody button').trigger('click'); await flushPromises();
  expect(h.app.StartInstall).toHaveBeenCalledTimes(1);
  const spec = h.app.StartInstall.mock.calls[0][0];
  h.emit(spec.sessionId, { status, phase: status, error: status === 'error' ? 'fixture failure' : '' }); await flushPromises();
  expect(h.app.GetFavorites).toHaveBeenCalledTimes(1);
  expect(h.app.GetDashboardStats).toHaveBeenCalledTimes(1);
  expect(wrapper.vm.installing).toBe(false);
  // An error leaves the terminal dialog visible; dismiss its real enabled close
  // button before interacting with the dashboard behind it.
  if (wrapper.vm.showProgress) {
    const close = wrapper.findComponent(InstallProgressDialog).get('button[data-action="close"]');
    expect(close.element.disabled).toBe(false); await close.trigger('click'); await flushPromises();
  }
  expect(wrapper.find('.install-modal').exists()).toBe(false);
  expect(dashboard().props('loading')).toBe(false);
  expect(managerButton(nodeTool).exists()).toBe(true);
  expect(managerButton(goTool).exists()).toBe(true);
  observe(`R3-FE-02-${status}-DOM`, { gate: 'GetFavorites', dashboardLoading: dashboard().props('loading'), modalPresent: wrapper.find('.install-modal').exists(), nodeButtonExists: managerButton(nodeTool).exists(), goButtonExists: managerButton(goTool).exists() });
  return { h, gate };
}
describe('R3-FE-02 terminal refresh must respect subsequent user selection', () => {
  for (const status of ['completed', 'error', 'cancelled']) {
    it(`R3-FE-02-${status}-A close during refresh`, async () => {
      const { h, gate } = await startSingleWithDelayedRefresh(status);
      await clickManager(nodeTool); expect(dashboard().props('expandedName')).toBe('');
      gate.resolve([nodeTool, goTool]); await flushPromises();
      observe(`R3-FE-02-${status}-A`, { userSelected: '', finalExpanded: dashboard().props('expandedName'), queries: h.app.GetInstalledVersions.mock.calls.map(call => call[0]), nativeButtonClicked: true });
      expect(dashboard().props('expandedName')).toBe('');
    });
    it(`R3-FE-02-${status}-B switch during refresh`, async () => {
      const { h, gate } = await startSingleWithDelayedRefresh(status);
      await clickManager(goTool); expect(dashboard().props('expandedName')).toBe('go');
      expect(dashboard().props('installedVersions')).toEqual(installed('1.0.0'));
      gate.resolve([nodeTool, goTool]); await flushPromises();
      observe(`R3-FE-02-${status}-B`, { userSelected: 'go', finalExpanded: dashboard().props('expandedName'), installed: dashboard().props('installedVersions'), queries: h.app.GetInstalledVersions.mock.calls.map(call => call[0]), nativeButtonClicked: true });
      expect(dashboard().props('expandedName')).toBe('go');
      expect(dashboard().props('installedVersions')).toEqual(installed('1.0.0'));
    });
  }
  it('R3-FE-02-C control: close before terminal remains closed', async () => {
    const gate = deferred(); const h = await setup({ GetFavorites: vi.fn(() => gate.promise) }, realDashboardStubs);
    await clickManager(nodeTool); await dashboard().get('.dashboard-updates tbody button').trigger('click'); await flushPromises();
    // Backgrounding a live install is a supported real button action.
    await wrapper.findComponent(InstallProgressDialog).get('button[data-action="background"]').trigger('click'); await flushPromises();
    await clickManager(nodeTool); expect(dashboard().props('expandedName')).toBe('');
    const spec = h.app.StartInstall.mock.calls[0][0]; h.emit(spec.sessionId, { status: 'completed' }); await flushPromises();
    gate.resolve([nodeTool, goTool]); await flushPromises();
    observe('R3-FE-02-C', { finalExpanded: dashboard().props('expandedName'), nativeButtonClicked: true }); expect(dashboard().props('expandedName')).toBe('');
  });
  it('R3-FE-02-D control: no intervening selection still refreshes expanded node', async () => {
    const { gate } = await startSingleWithDelayedRefresh('completed');
    gate.resolve([nodeTool, goTool]); await flushPromises();
    observe('R3-FE-02-D', { finalExpanded: dashboard().props('expandedName'), installed: dashboard().props('installedVersions') });
    expect(dashboard().props('expandedName')).toBe('node'); expect(dashboard().props('installedVersions')).toEqual(installed(oldVersion));
  });
});

describe('batch failure and cancellation bounded controls', () => {
  it('BATCH-FAIL: failed item retains old summary and pending update, releases batch ownership', async () => {
    const h = await setup(); await dashboardEvent('manage-versions', nodeTool); const spec = await startBatch(h);
    h.emit(spec.sessionId, { status: 'error', phase: 'error', error: 'fixture failure' }); await flushPromises();
    observe('BATCH-FAIL', { summary: dashboard().props('stats').installedTools, rows: wrapper.vm.batchItems.map(r => ({ tool: r.tool, status: r.status, active: r.active, error: r.error })), batchActive: wrapper.vm.batchActive, updates: wrapper.vm.availableUpdates });
    expect(wrapper.vm.batchActive).toBe(false); expect(wrapper.vm.showProgress).toBe(false);
    expect(wrapper.vm.batchItems[0]).toMatchObject({ active: false, status: 'error' });
    expect(dashboard().props('stats').installedTools[0].version).toBe(oldVersion); expect(wrapper.vm.availableUpdates).toHaveLength(1);
    expect(ui.message.info.mock.calls.at(-1)[0]).toContain('1');
    const retry = wrapper.vm.installAllUpdates(); await flushPromises(); expect(ui.dialog.warning).toHaveBeenCalledTimes(2); ui.dialog.warning.mock.calls.at(-1)[0].onNegativeClick(); await retry;
  });
  it('BATCH-CANCEL: acknowledgement remains busy until cancelled terminal, then releases ownership', async () => {
    const h = await setup(); const spec = await startBatch(h);
    const cancelling = wrapper.vm.cancelAllBatch(); await flushPromises();
    expect(h.app.CancelInstall).toHaveBeenCalledWith(spec.sessionId); expect(wrapper.vm.batchActive).toBe(true); expect(wrapper.vm.batchItems[0].active).toBe(true);
    h.emit(spec.sessionId, { status: 'cancelled', phase: 'Cancelled', canCancel: false }); await cancelling; await flushPromises();
    observe('BATCH-CANCEL', { batchActive: wrapper.vm.batchActive, showProgress: wrapper.vm.showProgress, rows: wrapper.vm.batchItems.map(r => ({ status: r.status, active: r.active })), updates: wrapper.vm.availableUpdates });
    expect(wrapper.vm.batchActive).toBe(false); expect(wrapper.vm.showProgress).toBe(false); expect(wrapper.vm.batchItems[0]).toMatchObject({ active: false, status: 'cancelled' });
    expect(wrapper.vm.availableUpdates).toHaveLength(1); expect(dashboard().props('stats').installedTools[0].version).toBe(oldVersion);
  });
});
