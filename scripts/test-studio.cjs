// UI integration tests. All desktop commands and content APIs are intercepted;
// this suite never starts the real backend, WeChat, certificate or network driver.
const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');

(async () => {
  const output = path.resolve(process.env.STUDIO_QA_OUTPUT || '.studio-qa');
  fs.mkdirSync(output, { recursive: true });
  const browser = await chromium.launch({ channel: 'msedge', headless: true });
  const context = await browser.newContext({ viewport: { width: 1440, height: 960 }, deviceScaleFactor: 1 });
  const page = await context.newPage();
  await page.addInitScript(() => {
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText: async text => { window.__copiedLog = text; } } });
  });
  const capture = (options) => process.env.STUDIO_CAPTURE === '0' ? Promise.resolve() : page.screenshot(options);
  const errors = [];
  page.on('pageerror', (error) => errors.push(error.message));
  const offlineFixtures = process.env.STUDIO_OFFLINE_FIXTURES === '1';
  const base = offlineFixtures ? 'http://studio.test' : (process.env.STUDIO_URL || 'http://127.0.0.1:17825');
  if (offlineFixtures) {
    // The browser receives local files and explicit fixtures through interception.
    // No server executable, real desktop API, WeChat connection or external host runs.
    const webRoot = path.resolve(process.env.STUDIO_WEB_ROOT || 'frontend/dist');
    const contentTypes = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.png': 'image/png', '.ico': 'image/x-icon', '.webmanifest': 'application/manifest+json' };
    await page.route('**/*', (route) => {
      const url = new URL(route.request().url());
      if (url.origin !== base) return route.abort();
      if (url.pathname === '/desktop/session') return route.fulfill({ contentType: 'application/json', body: JSON.stringify({ token: 'test-session' }) });
      if (url.pathname === '/desktop/status') return route.fulfill({ contentType: 'application/json', body: JSON.stringify({ state: 'idle', backend: { running: false, available: true }, channels: { ready: false } }) });
      const relative = ['/', '/studio', '/studio.html'].includes(url.pathname) ? 'studio.html' : decodeURIComponent(url.pathname).slice(1);
      const file = path.resolve(webRoot, relative);
      if (!file.startsWith(webRoot + path.sep) || !fs.existsSync(file) || !fs.statSync(file).isFile()) return route.fulfill({ status: 404, body: 'Unmocked request' });
      return route.fulfill({ contentType: contentTypes[path.extname(file)] || 'application/octet-stream', body: fs.readFileSync(file) });
    });
  }
  try {
    // The actual desktop preview must stay idle throughout the test.
    await page.goto(base);
    await page.getByRole('button', { name: '搜索', exact: true }).waitFor();
    await page.waitForFunction(() => document.getElementById('connect-button').textContent === '启动服务');
    assert.equal(await page.getByRole('button', { name: '搜索', exact: true }).isDisabled(), true);
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false);
    await capture({ path: path.join(output, 'desktop-idle.png'), fullPage: true });
    await page.setViewportSize({ width: 390, height: 844 });
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false);
    await capture({ path: path.join(output, 'mobile-idle.png'), fullPage: true });
    await page.setViewportSize({ width: 1440, height: 960 });

    let connected = false;
    let pageReady = true;
    let downloadDirectory = 'D:\\测试数据\\Downloads';
    let pickerCancelled = false;
    let settingsBlocked = false;
    let logMode = 'normal';
    let batch = { total: 0, done: 0, failed: 0, running: 0, isRunning: false, tasks: [] };
    const calls = [];
    const media = (id, title, author = '测试作者') => ({ id, nonceId: `nonce-${id}`, objectDesc: { description: title, media: [{ url: `https://finder.video.qq.com/test-${id}?encfilekey=test`, urlToken: '&token=preserved', decodeKey: '18446744073709551614', videoPlayLen: 72, spec: [{ fileFormat: 'xWT111', width: 1280, height: 720, fileSize: 0, videoBitrate: 2500 }] }] }, contact: { username: 'test-author', nickname: author }, createTime: 1760000000 });
    const sampleVideos = [media('1001', '测试视频：清晨街道的光影记录'), media('1002', '测试视频：一段适合慢慢看的城市散步'), media('1003', '测试视频：窗边的自然光与生活片段')];
    sampleVideos[0].objectDesc.media[0].width = 1920;
    sampleVideos[0].objectDesc.media[0].height = 1080;
    const response = (route, data, status = 200) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(data) });
    const ok = (route, data) => response(route, { code: 0, data });
    await page.route('**/desktop/**', (route) => {
      const request = route.request(), pathname = new URL(request.url()).pathname;
      calls.push({ path: pathname, method: request.method() });
      if (pathname === '/desktop/session') return response(route, { token: 'test-session' });
      if (pathname === '/desktop/logs') {
        if (logMode === 'error') return response(route, { error: '测试日志暂时不可读' }, 500);
        const source = new URL(request.url()).searchParams.get('source');
        return response(route, { source, fileName: source === 'backend' ? 'desktop-backend.log' : 'desktop.log', text: logMode === 'empty' ? '' : source === 'backend' ? '[测试] 下载完成 720×1280\nhttps://media.example/video?[已隐藏参数]\n<script>window.__unsafeLog = true</script>' : '[测试] 工作台窗口已连接', exists: logMode !== 'empty', truncated: source === 'backend', updatedAt: '2026-09-18T08:00:00Z' });
      }
      if (pathname === '/desktop/connect') connected = true;
      if (pathname === '/desktop/disconnect') connected = false;
      if (pathname === '/desktop/settings') {
        let reconnectRequired = false;
        if (request.method() === 'POST') {
          if (settingsBlocked) return response(route, { error: '还有未完成或已暂停的下载任务，请完成后再修改保存位置' }, 409);
          downloadDirectory = request.postDataJSON().downloadsDir;
          reconnectRequired = connected; connected = false;
        }
        return response(route, { downloadsDir: downloadDirectory, defaultDownloadsDir: 'D:\\测试数据\\Downloads', reconnectRequired });
      }
      if (pathname === '/desktop/choose-downloads') return response(route, { path: pickerCancelled ? '' : 'E:\\视频素材\\视频号', cancelled: pickerCancelled });
      if (pathname === '/desktop/status' || pathname === '/desktop/connect' || pathname === '/desktop/disconnect') return response(route, { state: connected ? pageReady ? 'ready' : 'needs_attention' : 'idle', hint: connected && !pageReady ? '微信已运行，但视频号页面尚未与下载服务连接。请刷新已打开的视频号页面。' : '', backend: { running: connected, owned: connected, ready: connected, apiReady: connected, available: true }, channels: { ready: connected && pageReady, wechatRunning: connected, clients: connected && pageReady ? 1 : 0 }, downloadsDir: downloadDirectory });
      return response(route, { ok: true });
    });
    await page.route('**/api/**', (route) => {
      const request = route.request(), url = new URL(request.url()), body = request.postDataJSON() || {};
      calls.push({ path: url.pathname, method: request.method(), body });
      if (url.pathname === '/api/channels/feed/search') {
        if (body.keyword === '非视频测试' || url.searchParams.get('keyword') === '非视频测试') return ok(route, { objectList: [{ ...media('2001', '测试图集：不可下载内容'), mediaType: 2 }], continueFlag: 0 });
        const more = body.next_marker || url.searchParams.get('next_marker');
        return ok(route, { objectList: more ? [media('1004', '测试视频：第二页的内容')] : sampleVideos, lastBuffer: more ? '' : 'page-two', continueFlag: more ? 0 : 1 });
      }
      if (url.pathname === '/api/channels/contact/search') return ok(route, { infoList: [{ contact: { username: 'test-author', nickname: '测试作者', signature: '用于验证作者搜索的模拟数据' } }], continueFlag: 0 });
      if (url.pathname === '/api/channels/follow/list') return ok(route, { errCode: 0, data: { contactList: body.next_marker ? [{ username: 'followed-2', nickname: '测试关注作者乙', signature: '关注列表第二页测试数据' }] : [{ username: 'followed-1', nickname: '测试关注作者甲', signature: '关注列表第一页测试数据' }], followCount: 2, continueFlag: body.next_marker ? 0 : 1, lastBuffer: body.next_marker ? '' : 'follow-page-two' } });
      if (url.pathname === '/api/channels/contact/feed/list') return ok(route, { object: [sampleVideos[0]], continueFlag: 0 });
      if (url.pathname === '/api/channels/share/resolve') return ok(route, { resolved: [{ id: '1005', title: '测试视频：分享链接解析结果', author: '测试作者', url: 'https://finder.video.qq.com/shared?encfilekey=test&token=preserved', key: '18446744073709551614', durationMs: 48000 }], failed: [{ inputUrl: 'https://weixin.qq.com/sph/invalid', error: '测试：该链接已失效', errorCode: 'INVALID_LINK' }] });
      if (url.pathname === '/api/channels/feed/profile') {
        const detail = structuredClone(sampleVideos.find(video => video.id === body.object_id) || sampleVideos[0]);
        if (detail.id === '1001') detail.objectDesc.media[0].spec.push({ fileFormat: 'HD1080', width: 1920, height: 1080, fileSize: 4000000, videoBitrate: 4500 });
        return ok(route, { object: detail });
      }
      if (url.pathname === '/api/downloads') return ok(route, { items: [{ id: 1, videoId: '1001', title: '测试视频：已保存的内容', author: '测试作者', filePath: 'D:\\测试数据\\Downloads\\测试视频.mp4', downloadTime: '2026-09-18T10:00:00+08:00', status: 'completed', size: 3000000 }, { id: 2, videoId: '1002', title: '测试视频：尚未保存的内容', status: 'pending' }], total: 2, totalPages: 1, page: 1, pageSize: 20 });
      return response(route, { code: 404, message: `Unmocked ${url.pathname}` }, 404);
    });
    await page.route('**/__wx_channels_api/**', (route) => {
      const request = route.request(), pathname = new URL(request.url()).pathname, body = request.postDataJSON() || {};
      calls.push({ path: pathname, method: request.method(), body, token: request.headers()['x-desktop-token'] });
      if (pathname.endsWith('batch_progress')) return response(route, { success: true, ...batch });
      if (pathname.endsWith('batch_start')) {
        batch = { total: body.videos.length, done: 0, failed: 0, running: body.videos.length, isRunning: true, tasks: body.videos.map((video) => ({ id: video.id, title: video.title, authorName: video.authorName, status: 'downloading', progress: 24, downloadedMB: 2.4, totalMB: 10 })) };
        return response(route, { success: true, total: batch.total, concurrency: 5 });
      }
      if (pathname.endsWith('batch_cancel')) { batch.running = 0; batch.isRunning = false; batch.tasks.forEach((task) => { task.status = 'pending'; }); }
      if (pathname.endsWith('batch_resume')) { batch.running = batch.tasks.length; batch.isRunning = true; batch.tasks.forEach((task) => { task.status = 'downloading'; }); }
      if (pathname.endsWith('batch_clear')) batch = { total: 0, done: 0, failed: 0, running: 0, isRunning: false, tasks: [] };
      return response(route, { success: true });
    });
    await page.reload();
    await page.locator('#connect-button').click();
    await page.getByText('微信已连接', { exact: true }).waitFor();
    pageReady = false;
    await page.locator('#panel-status').filter({ hasText: '连接未完成' }).waitFor();
    assert.equal(await page.locator('#step-wechat .step-state').innerText(), '运行中');
    assert.equal(await page.locator('#step-page .step-state').innerText(), '未连接');
    assert.equal(await page.locator('#connect-button').isEnabled(), true);
    assert.equal(await page.locator('#disconnect-button').isEnabled(), true);
    assert.equal(await page.locator('#open-wechat').isVisible(), true);
    assert.equal(await page.locator('#search-button').isDisabled(), true);
    assert.match(await page.locator('#statusbar-text').innerText(), /微信已运行，但视频号页面尚未与下载服务连接/);
    const connectCalls = calls.filter((call) => call.path === '/desktop/connect').length;
    await page.locator('#connect-button').click();
    await page.getByText('已请求打开微信视频号，请稍候', { exact: true }).waitFor();
    assert.ok(calls.some((call) => call.path === '/desktop/open-wechat'));
    assert.equal(calls.filter((call) => call.path === '/desktop/connect').length, connectCalls, 'Recovery must not start another backend');
    pageReady = true;
    await page.getByText('微信已连接', { exact: true }).waitFor();
    assert.equal(await page.locator('#search-button').isEnabled(), true);
    assert.equal(await page.locator('#connect-button').getAttribute('data-action'), 'connect');
    await page.getByRole('textbox', { name: '视频关键词' }).fill('测试关键词');
    await page.getByRole('button', { name: '搜索', exact: true }).click();
    await page.getByText(sampleVideos[0].objectDesc.description, { exact: true }).first().waitFor();
    assert.equal(await page.locator('.result-row').count(), 3);
    assert.match(await page.locator('#available-quality').innerText(), /720p/);
    assert.match(await page.locator('#video-detail').innerText(), /原视频尺寸，不代表可下载画质/);
    const titleButton = page.locator('[data-action="inspect"][data-id="1001"]');
    await titleButton.focus();
    await page.keyboard.press('Enter');
    assert.equal(await titleButton.evaluate((element) => element === document.activeElement), true, 'Inspect must preserve keyboard focus');
    await page.locator('[data-video-check="1001"]').check();
    await page.locator('[data-video-check="1002"]').check();
    await page.getByText('已选 2 个视频', { exact: true }).waitFor();
    await capture({ path: path.join(output, 'desktop-results-test-data.png'), fullPage: true });
    await page.setViewportSize({ width: 390, height: 844 });
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false);
    await capture({ path: path.join(output, 'mobile-results-test-data.png'), fullPage: true });
    await page.setViewportSize({ width: 1440, height: 960 });
    await page.locator('#download-selected').click();
    await page.locator('.task-row').first().waitFor();
    assert.equal(await page.locator('.task-row').count(), 2);
    const batchCall = calls.find((call) => call.path.endsWith('batch_start'));
    assert.equal(batchCall.token, 'test-session');
    assert.equal(batchCall.body.videos[0].key, '18446744073709551614');
    assert.match(batchCall.body.videos[0].url, /token=preserved/);
    assert.equal(batchCall.body.videos[0].resolution, '1920×1080', 'Fresh detail must upgrade a list preview to the highest available stream');
    assert.equal(batchCall.body.videos[0].fileFormat, 'HD1080');
    await page.locator('[data-view="find"]').click();
    await page.locator('[data-action="inspect"][data-id="1001"]').click();
    assert.match(await page.locator('#available-quality').innerText(), /1080p/);
    await page.locator('[data-view="tasks"]').click();
    await page.locator('#pause-batch').click();
    await page.locator('#resume-batch').waitFor({ state: 'visible' });
    assert.ok(calls.some((call) => call.path.endsWith('batch_cancel')));
    await page.reload();
    await page.locator('#resume-batch').waitFor({ state: 'visible' });
    assert.equal(await page.locator('#resume-batch').isEnabled(), true, 'Paused batch can resume after reloading');
    await page.locator('#resume-batch').click();
    await page.locator('#pause-batch').waitFor({ state: 'visible' });
    assert.ok(calls.some((call) => call.path.endsWith('batch_resume')));
    page.once('dialog', (dialog) => dialog.accept());
    await page.locator('#cancel-batch').click();
    await page.getByText('还没有下载任务', { exact: true }).waitFor();
    await page.locator('[data-view="history"]').click();
    await page.getByText('测试视频：已保存的内容', { exact: true }).waitFor();
    assert.match(await page.locator('.history-row').filter({ hasText: '测试视频：尚未保存的内容' }).innerText(), /等待下载/);
    await page.locator('[data-view="find"]').click();
    await page.getByRole('textbox', { name: '视频关键词' }).fill('测试关键词');
    await page.getByRole('button', { name: '搜索', exact: true }).click();
    await page.locator('#load-more').waitFor({ state: 'visible' });
    await page.locator('#load-more').click();
    await page.getByText('测试视频：第二页的内容', { exact: true }).first().waitFor();
    assert.equal(await page.locator('.result-row').count(), 4);
    await page.getByRole('tab', { name: '搜索作者', exact: true }).click();
    await page.getByRole('textbox', { name: '作者名称' }).fill('测试作者');
    await page.getByRole('button', { name: '搜索', exact: true }).click();
    await page.getByRole('button', { name: '查看作品', exact: true }).click();
    await page.getByRole('heading', { name: '测试作者 的作品', exact: true }).waitFor();
    await page.getByRole('tab', { name: '粘贴链接', exact: true }).click();
    await page.locator('#link-input').fill('https://weixin.qq.com/sph/valid\nhttps://weixin.qq.com/sph/invalid');
    await page.getByRole('button', { name: '解析链接', exact: true }).click();
    await page.getByText('测试视频：分享链接解析结果', { exact: true }).first().waitFor();
    await page.getByText('1 条链接未解析成功：测试：该链接已失效', { exact: true }).waitFor();
    await page.getByRole('tab', { name: '搜索视频', exact: true }).click();
    await page.getByRole('textbox', { name: '视频关键词' }).fill('非视频测试');
    await page.getByRole('button', { name: '搜索', exact: true }).click();
    await page.getByText('测试图集：不可下载内容', { exact: true }).first().waitFor();
    assert.equal(await page.locator('[data-video-check="2001"]').isDisabled(), true);
    assert.equal(await page.locator('#select-all').isDisabled(), true);
    assert.equal(await page.locator('#video-detail [data-action="download-one"]').isDisabled(), true);
    await page.locator('[data-view="following"]').click();
    await page.getByRole('heading', { name: '测试关注作者甲', exact: true }).waitFor();
    assert.match(await page.locator('#following-summary').innerText(), /已加载 1 位 \/ 共 2 位/);
    await page.locator('#following-more').click();
    await page.getByRole('heading', { name: '测试关注作者乙', exact: true }).waitFor();
    await page.locator('#following-filter').fill('乙');
    assert.equal(await page.locator('#following-list .author-row').count(), 1);
    await page.locator('#following-filter').clear();
    await page.locator('#following-list').getByRole('button', { name: '查看作品', exact: true }).first().click();
    await page.getByRole('heading', { name: '测试关注作者甲 的作品', exact: true }).waitFor();
    await page.getByRole('button', { name: '返回我的关注', exact: true }).click();
    assert.equal(await page.locator('#view-following').isVisible(), true);
    assert.equal(await page.locator('#following-list .author-row').count(), 2);
    await capture({ path: path.join(output, 'following-desktop-test-data.png'), fullPage: true });
    await page.setViewportSize({ width: 390, height: 844 });
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false);
    await capture({ path: path.join(output, 'following-mobile-test-data.png'), fullPage: true });
    await page.setViewportSize({ width: 1440, height: 960 });
    await page.locator('[data-view="settings"]').click();
    await page.waitForFunction(() => document.getElementById('download-directory').value === 'D:\\测试数据\\Downloads');
    await page.locator('#choose-download-directory').click();
    await page.waitForFunction(() => document.getElementById('download-directory').value === 'E:\\视频素材\\视频号');
    assert.equal(downloadDirectory, 'D:\\测试数据\\Downloads', 'Picking alone must not persist the directory');
    await page.locator('#save-download-directory').click();
    await page.waitForFunction(() => document.getElementById('current-download-directory').textContent === 'E:\\视频素材\\视频号');
    assert.equal(downloadDirectory, 'E:\\视频素材\\视频号');
    assert.equal(connected, true, 'Idle service reconnects after saving the new location');
    pickerCancelled = true;
    await page.locator('#choose-download-directory').click();
    await page.getByText('已取消选择，保存位置未变。', { exact: true }).waitFor();
    assert.equal(await page.locator('#download-directory').inputValue(), downloadDirectory);
    settingsBlocked = true;
    await page.locator('#download-directory').fill('F:\\另一个保存位置');
    await page.locator('#save-download-directory').click();
    await page.getByText('还有未完成或已暂停的下载任务，请完成后再修改保存位置', { exact: true }).waitFor();
    assert.equal(downloadDirectory, 'E:\\视频素材\\视频号', 'An active task blocks saving and preserves the old folder');
    settingsBlocked = false;
    await page.reload();
    await page.waitForFunction(() => document.getElementById('download-directory').value === 'E:\\视频素材\\视频号');
    await capture({ path: path.join(output, 'settings-desktop-test-data.png'), fullPage: true });
    await page.setViewportSize({ width: 390, height: 844 });
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false);
    await capture({ path: path.join(output, 'settings-mobile-test-data.png'), fullPage: true });
    await page.waitForFunction(() => {
      const selected = document.querySelector('.navigation .is-active').getBoundingClientRect();
      const navigation = document.querySelector('.navigation').getBoundingClientRect();
      return selected.left >= navigation.left - 1 && selected.right <= navigation.right + 1;
    });
    await page.setViewportSize({ width: 1440, height: 960 });
    await page.locator('[data-view="logs"]').click();
    await page.locator('#log-output').waitFor();
    assert.match(await page.locator('#log-output').inputValue(), /下载完成 720×1280/);
    assert.equal(await page.evaluate(() => window.__unsafeLog), undefined, 'Log text must not execute as HTML');
    await page.locator('#copy-logs').click();
    assert.match(await page.evaluate(() => window.__copiedLog), /\[已隐藏参数\]/);
    await page.locator('#open-logs').click();
    assert.ok(calls.some(call => call.path === '/desktop/open-logs' && call.method === 'POST'));
    await page.locator('#log-source').selectOption('desktop');
    await page.waitForFunction(() => document.getElementById('log-output')?.value.includes('工作台窗口已连接'));
    logMode = 'error';
    await page.locator('#refresh-logs').click();
    await page.locator('#logs-error').waitFor();
    assert.match(await page.locator('#log-output').inputValue(), /工作台窗口已连接/);
    logMode = 'empty';
    await page.locator('#refresh-logs').click();
    await page.getByRole('heading', { name: '暂无日志', exact: true }).waitFor();
    logMode = 'normal';
    await page.locator('#log-source').selectOption('backend');
    await page.locator('#log-output').waitFor();
    await capture({ path: path.join(output, 'logs-desktop-test-data.png'), fullPage: true });
    await page.setViewportSize({ width: 390, height: 844 });
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > innerWidth), false);
    await capture({ path: path.join(output, 'logs-mobile-test-data.png'), fullPage: true });
    assert.equal(errors.length, 0, errors.join('\n'));
    const realStatus = offlineFixtures ? { backend: { running: false } } : await fetch(`${base}/desktop/status`).then((res) => res.json());
    assert.equal(realStatus.backend.running, false, 'Real backend must never be started by UI fixtures');
    fs.writeFileSync(path.join(output, 'result.json'), JSON.stringify({ passed: true, pageErrors: errors, calls, realBackendRunning: realStatus.backend.running }, null, 2));
    console.log('PASS: Vue startup, responsive layout, connection recovery, search, following, freshest highest-quality download, tasks, history, settings, logs/error/empty/copy; real backend stayed stopped.');
  } finally { await browser.close(); }
})().catch((error) => { console.error(error); process.exitCode = 1; });
