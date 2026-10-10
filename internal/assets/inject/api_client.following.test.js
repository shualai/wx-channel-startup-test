const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const test = require('node:test');

function environment(groups, username = '') {
  let elapsed = 0;
  const sandbox = {
    console: { log() {}, warn() {}, error() {} },
    document: { readyState: 'loading', hidden: false, addEventListener() {} },
    location: { pathname: '/web/pages/home', href: 'https://channels.weixin.qq.com/web/pages/home' },
    navigator: { userAgent: 'following-test' },
    URL, URLSearchParams, encodeURIComponent, decodeURIComponent,
    Date: { now() { return elapsed; } },
    setTimeout(callback, delay) { elapsed += delay; callback(); return 1; },
    clearTimeout() {}, setInterval() {}, clearInterval() {},
    __wx_username: username,
    WXU: groups,
  };
  sandbox.window = sandbox;
  vm.createContext(sandbox);
  vm.runInContext(fs.readFileSync(path.join(__dirname, 'api_client.js'), 'utf8'), sandbox);
  const responses = [];
  sandbox.__wx_api_client.sendResponse = (id, data) => responses.push({ id, data });
  return { sandbox, api: sandbox.__wx_api_client, responses };
}

test('following locates real methods in every API group and preserves cursor exactly once', async () => {
  for (const group of ['API', 'API2', 'API4']) {
    const cursor = 'opaque+/%2F=';
    const calls = [];
    const service = {
      async finderGetFollowList(payload) {
        assert.equal(this, service, 'service receiver must be preserved');
        calls.push(payload);
        return { errCode: 0, data: { contactList: [{ username: 'author@finder' }], followCount: 123, lastBuffer: cursor, continueFlag: 1 } };
      },
    };
    const env = environment({ [group]: service }, 'current@finder');
    await env.api.handleAPICall({ id: group, key: 'key:channels:follow_list', body: { next_marker: encodeURIComponent(cursor), username: 'injected@finder' } });
    assert.equal(calls.length, 1);
    assert.equal(calls[0].lastBuffer, cursor);
    assert.equal(calls[0].finderUsername, 'current@finder');
    assert.equal(env.responses[0].data.data.followCount, 123);
    assert.equal(env.api.collectClientState().methods.finderGetFollowList, true);
  }
});

test('following uses local finderInit for current identity when init event was missed', async () => {
  let received;
  const env = environment({
    API: { async finderInit() { return { errCode: 0, data: { mainFinderUsername: 'local@finder' } }; } },
    API4: { async finderGetFollowList(payload) { received = payload; return { errCode: 0, data: { contactList: [], followCount: 0 } }; } },
  });
  await env.api.handleAPICall({ id: 'init', key: 'key:channels:follow_list', body: { username: 'ignored' } });
  assert.equal(received.finderUsername, 'local@finder');
  assert.equal(env.sandbox.__wx_username, 'local@finder');
});

test('unsupported page fails explicitly instead of returning an empty author list', async () => {
  const env = environment({ API: {}, API2: {}, API4: {} });
  await env.api.handleAPICall({ id: 'unsupported', key: 'key:channels:follow_list', body: {} });
  assert.equal(env.responses[0].data.errCode, 501);
  assert.equal(env.responses[0].data.data, undefined);
  assert.equal(env.api.collectClientState().methods.finderGetFollowList, false);
});

test('API discovery recognizes following-only exports without requiring interaction API', () => {
  let loaded;
  const sandbox = {
    console: { log() {}, warn() {}, error() {} },
    WXE: { onAPILoaded(callback) { loaded = callback; } },
  };
  sandbox.window = sandbox;
  vm.createContext(sandbox);
  vm.runInContext(fs.readFileSync(path.join(__dirname, 'utils.js'), 'utf8'), sandbox);
  const service = { finderGetFollowList() {} };
  loaded({ nilExport: null, accountService: service });
  assert.equal(sandbox.WXU.API4, service);
});
