import test from 'node:test';
import assert from 'node:assert/strict';
import { computed, isReactive, markRaw } from 'vue';
import { useWorkbench } from '../src/composables/useWorkbench.js';

function harness(t, fetchImpl = async () => { throw new Error('Unexpected request'); }) {
  const originals = new Map(['window', 'document', 'fetch'].map(key => [key, Object.getOwnPropertyDescriptor(globalThis, key)]));
  const window = new EventTarget();
  window.location = { hash: '' };
  window.history = { replaceState(_state, _title, hash) { window.location.hash = hash; } };
  window.confirm = () => true;
  Object.defineProperties(globalThis, {
    window: { configurable: true, writable: true, value: window },
    document: { configurable: true, writable: true, value: { hidden: false } },
    fetch: { configurable: true, writable: true, value: fetchImpl },
  });
  const wb = useWorkbench();
  t.after(() => {
    wb.dispose();
    for (const [key, descriptor] of originals) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor);
      else delete globalThis[key];
    }
  });
  return { wb, window };
}

const response = body => ({ ok: true, status: 200, json: async () => body });
const idleStatus = { state: 'idle', backend: { running: false, available: true }, channels: { ready: false } };
const readyStatus = { state: 'ready', backend: { running: true, apiReady: true }, channels: { ready: true } };
const emptyBatch = { code: 0, data: { total: 0, done: 0, failed: 0, running: 0, isRunning: false, tasks: [] } };

test('selection and details are Vue reactive, with unsupported media excluded', t => {
  const { wb } = harness(t);
  assert.equal(isReactive(wb.state), true);
  wb.state.items = [{ id: 'one', title: '视频', canDownload: true }, { id: 'two', title: '图集', canDownload: false }];
  const count = computed(() => wb.state.selected.size);
  wb.selectAll(true);
  assert.equal(count.value, 1);
  assert.equal(wb.state.selected.has('one'), true);
  wb.selectVideo('two', true);
  assert.equal(count.value, 1);
  wb.inspect('one');
  assert.equal(wb.state.focus, 'one');
  wb.clearSelection();
  assert.equal(count.value, 0);
});

test('a stale search cannot overwrite a later mode or restore its selection', async t => {
  const { wb } = harness(t);
  let resolveSearch;
  let oldSignal;
  wb.state.ready = true;
  wb.state.api = markRaw({ searchVideos: (_query, { signal }) => {
    oldSignal = signal;
    return new Promise(resolve => { resolveSearch = resolve; });
  } });
  wb.state.queryText = '第一条搜索';
  const pending = wb.search();
  wb.setMode('author');
  assert.equal(oldSignal.aborted, true);
  resolveSearch({ items: [{ id: 'stale', canDownload: true }], hasMore: true, nextCursor: 'stale' });
  await pending;
  assert.equal(wb.state.mode, 'author');
  assert.deepEqual(wb.state.items, []);
  assert.deepEqual(wb.state.authors, []);
  assert.equal(wb.state.loading, false);
  assert.equal(wb.state.hasMore, false);
});

test('initialization and status polling leave a manually stopped service stopped', async t => {
  const calls = [];
  const { wb } = harness(t, async (path, options) => {
    calls.push({ path, options });
    if (path === '/desktop/session') return response({ token: 'local-test-token' });
    if (path === '/desktop/status') return response(idleStatus);
    if (path === '/desktop/disconnect') return response({ ok: true });
    throw new Error(`Unexpected request: ${path}`);
  });
  await wb.init();
  await wb.init();
  await wb.disconnect();
  await wb.pollStatus();
  assert.equal(wb.state.initialized, true);
  assert.equal(wb.state.serviceReady, false);
  assert.equal(calls.filter(call => call.path === '/desktop/session').length, 1);
  assert.equal(calls.some(call => call.path === '/desktop/connect'), false);
  assert.equal(calls.find(call => call.path === '/desktop/disconnect').options.headers['X-Desktop-Token'], 'local-test-token');
  assert.ok(calls.every(call => !call.path.includes('local-test-token')), 'tokens stay out of URLs');
});

test('download directory saving reconnects only when the launcher requests it', async t => {
  const calls = [];
  let reconnect = false;
  const { wb } = harness(t, async (path, options) => {
    calls.push({ path, options });
    if (path === '/desktop/settings') return response({ downloadsDir: JSON.parse(options.body).downloadsDir, reconnectRequired: reconnect });
    if (path === '/desktop/status') return response(idleStatus);
    if (path === '/desktop/connect') return response(readyStatus);
    if (path === '/__wx_channels_api/batch_progress') return response(emptyBatch);
    throw new Error(`Unexpected request: ${path}`);
  });
  const { default: StudioAPI } = await import('../src/api/studio-api.js');
  wb.state.token = 'directory-token';
  wb.state.api = markRaw(new StudioAPI({ desktopToken: wb.state.token }));
  wb.state.settings = { downloadsDir: 'D:\\Videos', defaultDownloadsDir: 'D:\\Default' };
  wb.state.settingsDraft = 'E:\\视频素材';
  await wb.saveDownloadDirectory();
  assert.equal(wb.state.settings.downloadsDir, 'E:\\视频素材');
  assert.equal(calls.some(call => call.path === '/desktop/connect'), false);
  reconnect = true;
  wb.state.settingsDraft = 'F:\\新目录';
  await wb.saveDownloadDirectory();
  assert.equal(wb.state.settings.downloadsDir, 'F:\\新目录');
  assert.equal(calls.filter(call => call.path === '/desktop/connect').length, 1);
  const saves = calls.filter(call => call.path === '/desktop/settings');
  assert.ok(saves.every(call => call.options.headers['X-Desktop-Token'] === 'directory-token'));
});

test('following pagination deduplicates authors and preserves the list after entering works', async t => {
  const { wb } = harness(t);
  wb.state.ready = true;
  const pages = [
    { items: [{ id: 'one', username: 'one', name: '作者甲' }], total: 2, nextCursor: { lastBuffer: '%opaque+' }, hasMore: true },
    { items: [{ id: 'one', username: 'one', name: '作者甲' }, { id: 'two', username: 'two', name: '作者乙' }], total: 2, nextCursor: null, hasMore: false },
  ];
  wb.state.api = markRaw({
    following: async () => pages.shift(),
    authorVideos: async username => ({ items: [{ id: `${username}-video`, canDownload: true }], hasMore: false, nextCursor: null }),
  });
  await wb.loadFollowing();
  await wb.loadFollowing(true);
  assert.equal(wb.state.following.items.length, 2);
  await wb.showFollowingAuthor('two');
  assert.equal(wb.state.authorSource, 'following');
  assert.equal(wb.state.items[0].id, 'two-video');
  wb.backToAuthors();
  assert.equal(wb.state.view, 'following');
  assert.equal(wb.state.following.items.length, 2);
});

test('dispose aborts outstanding searches and prevents retained credentials or late results', async t => {
  const { wb, window } = harness(t);
  let resolveSearch;
  let signal;
  wb.state.token = 'ephemeral-token';
  wb.state.ready = true;
  wb.state.queryText = '待取消';
  wb.state.api = markRaw({ searchVideos: (_query, options) => {
    signal = options.signal;
    return new Promise(resolve => { resolveSearch = resolve; });
  } });
  const pending = wb.search();
  wb.dispose();
  assert.equal(signal.aborted, true);
  assert.equal(wb.state.token, '');
  assert.equal(wb.state.api, null);
  resolveSearch({ items: [{ id: 'late' }], hasMore: false });
  await pending;
  window.dispatchEvent(new Event('pageshow'));
  assert.deepEqual(wb.state.items, []);
  assert.equal(wb.state.stopped, true);
});

test('log source changes reject late responses and work without the download service', async t => {
  const pending = new Map();
  const { wb } = harness(t, path => new Promise(resolve => pending.set(path, resolve)));
  wb.state.token = 'local-session';
  const oldRequest = wb.loadLogs('backend');
  const currentRequest = wb.loadLogs('desktop');
  pending.get('/desktop/logs?source=desktop')(response({ source: 'desktop', text: 'window ready', exists: true }));
  await currentRequest;
  pending.get('/desktop/logs?source=backend')(response({ source: 'backend', text: 'old download log', exists: true }));
  await oldRequest;
  assert.equal(wb.state.logSource, 'desktop');
  assert.equal(wb.state.logs.text, 'window ready');
  assert.equal(wb.state.logsLoading, false);
  assert.equal(wb.state.serviceReady, false);
});

test('log read failures keep prior content and opening the folder uses authenticated POST', async t => {
  const calls = [];
  const { wb } = harness(t, async (path, options) => {
    calls.push({ path, options });
    if (path.startsWith('/desktop/logs')) return { ok: false, status: 500, json: async () => ({ error: '无法读取日志' }) };
    return response({ ok: true });
  });
  wb.state.token = 'log-session';
  wb.state.logs = { source: 'backend', text: 'previous lines' };
  await wb.loadLogs();
  assert.match(wb.state.logsError, /无法读取日志/);
  assert.equal(wb.state.logs.text, 'previous lines');
  await wb.openLogFolder();
  const open = calls.find(call => call.path === '/desktop/open-logs');
  assert.equal(open.options.method, 'POST');
  assert.equal(open.options.headers['X-Desktop-Token'], 'log-session');
  assert.deepEqual(JSON.parse(open.options.body), { source: 'backend' });
});
