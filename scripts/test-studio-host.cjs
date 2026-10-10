const { spawn } = require('node:child_process');
const fs = require('node:fs');
const path = require('node:path');
const assert = require('node:assert/strict');
const os = require('node:os');
const crypto = require('node:crypto');
const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');

(async () => {
  let base = path.resolve(process.env.STUDIO_PACKAGE || 'dist/workbench');
  fs.mkdirSync('.desktop-preview', { recursive: true });
  fs.mkdirSync('.studio-qa/vue', { recursive: true });
  const singleFile = process.env.STUDIO_SINGLE_FILE === '1';
  if (singleFile) {
    const isolated = fs.mkdtempSync(path.resolve('.desktop-preview/one-exe-'));
    fs.copyFileSync(path.join(base, '视频号下载工作台.exe'), path.join(isolated, '视频号下载工作台.exe'));
    base = isolated;
    assert.deepEqual(fs.readdirSync(base), ['视频号下载工作台.exe']);
  }
  const data = fs.mkdtempSync(path.resolve('.desktop-preview/vue-host-'));
  const child = spawn(path.join(base, '视频号下载工作台.exe'), ['--no-browser', '--data-dir', data], { cwd: base, windowsHide: true, stdio: ['ignore', 'pipe', 'pipe'] });
  let output = '';
  let stderr = '';
  let spawnError;
  child.on('error', error => { spawnError = error; });
  child.stdout.on('data', chunk => { output = (output + chunk).slice(-131072); });
  child.stderr.on('data', chunk => { stderr = (stderr + chunk).slice(-131072); });
  const environment = { platform: os.platform(), release: os.release(), node: process.version,
    exeSha256: crypto.createHash('sha256').update(fs.readFileSync(path.join(base, '视频号下载工作台.exe'))).digest('hex') };
  let browser;
  try {
    let origin;
    const startupDeadline = Date.now() + 35000;
    while (Date.now() < startupDeadline) {
      const log = path.join(data, 'desktop.log');
      if (fs.existsSync(log)) {
        const content = fs.readFileSync(log, 'utf8');
        if (content.includes('Desktop UI startup check passed')) origin = content.match(/Desktop UI listening at (http:\/\/127\.0\.0\.1:\d+)/)?.[1];
      }
      if (origin) break;
      if (spawnError) throw spawnError;
      if (child.exitCode !== null) throw new Error('Host exited before startup validation');
      await new Promise(resolve => setTimeout(resolve, 100));
    }
    assert.ok(origin, 'Actual packaged host must pass startup checks');
    const errors = [];
    browser = await chromium.launch({ channel: 'msedge', headless: true });
    const page = await browser.newPage({ viewport: { width: 1440, height: 960 } });
    page.on('pageerror', error => errors.push(error.message));
    await page.goto(origin + '/studio');
    await page.getByRole('heading', { name: '查找视频', exact: true }).waitFor();
    await page.waitForFunction(() => document.getElementById('connect-button').textContent === '启动服务');
    assert.equal(await page.locator('#app[data-ui="vue3"]').count(), 1);
    await page.locator('[data-view="settings"]').click();
    await page.waitForFunction(() => !document.getElementById('download-directory').disabled);
    await page.reload();
    await page.waitForFunction(() => !document.getElementById('download-directory').disabled);
    fs.mkdirSync(path.join(data, 'backend'), { recursive: true });
    fs.writeFileSync(path.join(data, 'backend', 'desktop-backend.log'), 'download complete\nurl=https://media.example/video?token=test-secret&encfilekey=test-key\n');
    await page.locator('[data-view="logs"]').click();
    await page.locator('#log-output').waitFor();
    const logText = await page.locator('#log-output').inputValue();
    assert.match(logText, /download complete/);
    assert.doesNotMatch(logText, /test-secret|test-key/);
    await page.locator('#log-source').selectOption('desktop');
    await page.waitForFunction(() => document.getElementById('log-output')?.value.includes('Desktop UI startup check passed'));
    // Exercise the installed page error handler without crashing the renderer.
    await page.evaluate(async () => {
      window.dispatchEvent(new ErrorEvent('error', { error: new Error('synthetic-page-failure token=qa-hidden-token') }));
    });
    await page.waitForFunction(async () => {
      const session = await fetch('/desktop/session').then(r => r.json());
      const report = await fetch('/desktop/logs?source=desktop', { headers: { 'X-Desktop-Token': session.token } }).then(r => r.json());
      return report.text.includes('synthetic-page-failure');
    });
    await page.locator('#log-source').selectOption('diagnostics');
    await page.waitForFunction(() => document.getElementById('log-output')?.value.includes('synthetic-page-failure'));
    const report = await page.locator('#log-output').inputValue();
    assert.match(report, /软件构建|LAUNCH_START/);
    assert.doesNotMatch(report, /test-secret|test-key|qa-hidden-token/);
    const downloaded = page.waitForEvent('download');
    await page.locator('#export-diagnostics').click();
    const diagnosticDownload = await downloaded;
    await diagnosticDownload.saveAs(path.resolve('.studio-qa/vue/exported-diagnostics.txt'));
    assert.match(fs.readFileSync('.studio-qa/vue/exported-diagnostics.txt', 'utf8'), /synthetic-page-failure/);
    await page.screenshot({ path: path.resolve('.studio-qa/vue/diagnostics-desktop.png'), fullPage: true });
    await page.setViewportSize({ width: 640, height: 900 });
    await page.screenshot({ path: path.resolve('.studio-qa/vue/diagnostics-narrow.png'), fullPage: true });
    await page.setViewportSize({ width: 1440, height: 960 });
    await page.locator('[data-view="find"]').click();
    await page.screenshot({ path: path.resolve('.studio-qa/vue/packaged-host.png'), fullPage: true });
    const snapshot = await fetch(origin + '/desktop/status').then(res => res.json());
    assert.equal(snapshot.autoConnectEnabled, false);
    assert.equal(snapshot.backend.running, false);
    assert.equal(snapshot.backend.available, true, 'The download engine must be available without starting it');
    if (singleFile) {
      const versions = fs.readdirSync(path.join(data, 'runtime'));
      assert.equal(versions.length, 1);
      const extracted = path.join(data, 'runtime', versions[0]);
      assert.equal(fs.readFileSync(path.join(extracted, 'wx_channel.exe')).subarray(0, 2).toString(), 'MZ');
      assert.ok(fs.existsSync(path.join(extracted, 'web', 'studio.html')));
      assert.ok(fs.existsSync(path.join(extracted, 'LICENSE')));
      assert.deepEqual(fs.readdirSync(base), ['视频号下载工作台.exe'], 'Do not unpack files next to the distributed EXE');
    }
    assert.equal(errors.length, 0, errors.join('\n'));
    const legacy = await fetch(origin + '/js/studio.js');
    assert.equal(legacy.status, 404, 'Legacy workbench script must not ship');
    const proof = { passed: true, environment, singleFile, vueMounted: true, startupCheck: true, reload: true, authenticatedLogs: true, logRedaction: true, backendRunning: false, pageErrors: errors, legacyScriptStatus: legacy.status,
      scope: 'Packaged host and headless Edge UI only. No interactive app window, WeChat login, capture driver or actual video download was tested.' };
    fs.writeFileSync('.studio-qa/vue/packaged-host-result.json', JSON.stringify(proof, null, 2));
    console.log(JSON.stringify(proof));
  } catch (error) {
    fs.writeFileSync('.studio-qa/vue/packaged-host-result.json', JSON.stringify({ passed: false, environment, error: error.message }, null, 2));
    throw error;
  } finally {
    fs.writeFileSync('.studio-qa/vue/host-output.log', output + '\n' + stderr);
    if (browser) await browser.close();
    if (child.exitCode === null) child.kill();
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
