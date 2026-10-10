const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const source = fs.readFileSync(path.join(__dirname, 'api_client.js'), 'utf8');
const sandbox = {
  console: { log() {}, error() {}, warn() {} },
  document: { readyState: 'loading', addEventListener() {} },
};
sandbox.window = sandbox;
vm.createContext(sandbox);
vm.runInContext(source, sandbox, { filename: 'api_client.js' });
const api = sandbox.__wx_api_client;
const messages = [];
api.connected = true;
api.ws = { send(value) { messages.push(value); } };
const limit = 16 * 1024 * 1024;

function send(id, content) {
  api.sendResponse(id, { errCode: 0, content });
  assert.equal(messages.length, 1, 'each response must send exactly one frame');
  const raw = messages.pop();
  assert.ok(Buffer.byteLength(raw, 'utf8') <= limit, 'the frame must fit the server limit');
  const parsed = JSON.parse(raw);
  assert.equal(parsed.type, 'api_response');
  assert.equal(parsed.data.id, id, 'the response must preserve the pending request id');
  assert.equal(api.connected, true, 'oversized responses must not disconnect the page');
  return parsed;
}

const largerThanOldLimit = 'x'.repeat(2 * 1024 * 1024);
assert.equal(send('large', largerThanOldLimit).data.data.content, largerThanOldLimit);

for (const [id, text] of [
  ['ascii', 'x'.repeat(limit)],
  ['cjk', '中'.repeat(Math.ceil(limit / 3))],
  ['emoji', '😀'.repeat(Math.ceil(limit / 4))],
]) {
  const response = send(id, text);
  assert.notEqual(response.data.errCode, 0, `${id} exceeding UTF-8 byte limit must fail`);
  assert.match(response.data.errMsg, /16 MiB/);
  assert.equal(response.data.data.errCode, response.data.errCode);
  assert.equal(response.data.data.content, undefined, 'error response must omit the large payload');
}

const emptyFrame = JSON.stringify({
  type: 'api_response',
  data: { id: 'edge', data: { errCode: 0, content: '' }, errCode: 0, errMsg: 'ok' },
});
const exactContent = 'x'.repeat(limit - Buffer.byteLength(emptyFrame));
assert.equal(send('edge', exactContent).data.errCode, 0, 'exactly 16 MiB is allowed');
assert.notEqual(send('edge', exactContent + 'x').data.errCode, 0, 'one byte over is rejected');
assert.equal(send('after-error', 'small response').data.errCode, 0, 'subsequent responses still work');
console.log('api_client response size tests passed');
