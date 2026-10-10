import test from 'node:test';
import assert from 'node:assert/strict';
import StudioAPI from '../src/api/studio-api.js';

const envelope = data => ({ code: 0, data });
const page = data => envelope({ errCode: 0, data });
const idle = envelope({ total: 0, done: 0, failed: 0, running: 0, tasks: null });
const response = (payload, status = 200) => ({ ok: status >= 200 && status < 300, status, json: async () => payload });
function mockAPI(replies) {
    const calls = [];
    const api = new StudioAPI({ desktopToken: 'desktop-secret', token: 'local-secret', fetch: async (url, options) => {
        calls.push({ url, ...options, body: options.body ? JSON.parse(options.body) : undefined });
        assert.ok(replies.length, `Unexpected request ${url}`);
        const reply = replies.shift();
        return typeof reply === 'function' ? reply(url, options) : response(reply);
    } });
    return { api, calls };
}
const upstreamVideo = {
    id: '18446744073709551610', objectNonceId: 'nonce-1', createtime: 1715760000,
    contact: { username: 'creator-1', nickname: '示例作者', headUrl: 'https://img.test/a.jpg' },
    objectDesc: { mediaType: 4, description: '保留原始标题', media: [{
        url: 'https://finder.video.qq.com/stodownload?encfilekey=a%2Bb', urlToken: '&token=c%2Fd+e',
        decodeKey: '18446744073709551613', thumbUrl: 'https://img.test/video.jpg', videoPlayLen: 12,
        fileSize: 1048576, videoResolution: '1080p',
        spec: [{ fileFormat: 'xWT111', width: 1920, height: 1080, bitRate: 4800 }]
    }] }
};

test('normalizes actual page media without altering signed URLs or uint64 strings', () => {
    const video = StudioAPI.normalizeVideo(upstreamVideo);
    assert.equal(video.id, upstreamVideo.id);
    assert.equal(video.key, '18446744073709551613');
    assert.equal(video.url, 'https://finder.video.qq.com/stodownload?encfilekey=a%2Bb&token=c%2Fd+e');
    assert.equal(video.author, '示例作者');
    assert.equal(video.nonceId, 'nonce-1');
    assert.equal(video.authorId, 'creator-1');
    assert.equal(video.duration, 12000);
    assert.equal(video.quality, '1080p');
    assert.equal(video.publishTime, new Date(1715760000000).toISOString());
    assert.strictEqual(video.raw, upstreamVideo);
    assert.deepEqual(StudioAPI.normalizeVideo(video), video);
});

test('retains original and rendition metadata through repeated normalization', () => {
    const input = structuredClone(upstreamVideo);
    const media = input.objectDesc.media[0];
    media.fullUrl = 'https://finder.video.qq.com/full?sign=%2f+A&token=a%2Bb';
    media.fullWidth = 3840;
    media.fullHeight = 2160;
    media.width = 1920;
    media.height = 1080;
    media.spec.push({ fileFormat: 'xWT128', width: 720, height: 1280, fileSize: 4739564, videoBitrate: 1800 });
    let video = StudioAPI.normalizeVideo(input);
    for (let index = 0; index < 3; index++) {
        const next = StudioAPI.normalizeVideo(video);
        assert.deepEqual(next, video);
        assert.equal(next.fullUrl, media.fullUrl);
        assert.deepEqual(next.spec, media.spec);
        assert.equal(next.key, media.decodeKey);
        assert.equal(next.sourceSize, media.fileSize);
        assert.equal(next.sourceWidth, 3840);
        assert.equal(next.sourceHeight, 2160);
        video = next;
    }
});

test('source dimensions fall back to media dimensions without borrowing a rendition size', () => {
    const input = structuredClone(upstreamVideo);
    const media = input.objectDesc.media[0];
    media.width = 1880;
    media.height = 1080;
    media.fullWidth = 0;
    media.fullHeight = 0;
    media.spec = [{ fileFormat: 'xWT111', width: 1256, height: 720 }];
    const video = StudioAPI.normalizeVideo(input);
    assert.equal(video.sourceWidth, 1880);
    assert.equal(video.sourceHeight, 1080);
    assert.deepEqual(StudioAPI.normalizeVideo(video), video);
    delete media.width;
    delete media.height;
    assert.equal(StudioAPI.normalizeVideo(input).sourceWidth, 0);
    assert.equal(StudioAPI.normalizeVideo(input).sourceHeight, 0);
});

test('quality summary separates the reported 1080p source from the selected 720p stream', () => {
    const input = structuredClone(upstreamVideo);
    Object.assign(input.objectDesc.media[0], { width: 1080, height: 1920,
        spec: [{ fileFormat: 'xWT111', width: 720, height: 1280, videoBitrate: 1848 }] });
    assert.deepEqual(StudioAPI.downloadQualityInfo(input), {
        canDownload: true, mode: 'specific', width: 720, height: 1280,
        fileFormat: 'xWT111', sourceWidth: 1080, sourceHeight: 1920
    });
    input.objectDesc.media[0].spec.push({ fileFormat: 'provided1080', width: 1080, height: 1920 });
    assert.equal(StudioAPI.downloadQualityInfo(input).height, 1920);
    assert.equal(StudioAPI.downloadQualityInfo(input).fileFormat, 'provided1080');
});

test('quality summary reports an original URL independently from unverified original dimensions', () => {
    const input = structuredClone(upstreamVideo);
    Object.assign(input.objectDesc.media[0], { fullUrl: 'https://cdn.test/original?secret=must-not-leak', width: 1080, height: 1920 });
    assert.deepEqual(StudioAPI.downloadQualityInfo(input), {
        canDownload: true, mode: 'original', width: 0, height: 0,
        fileFormat: '', sourceWidth: 1080, sourceHeight: 1920
    });
    assert.equal(StudioAPI.downloadQualityInfo({ id: 'x', quality: '1080p' }).mode, 'unknown');
    assert.equal(StudioAPI.downloadQualityInfo({ ...input, canDownload: false }).mode, 'unknown');
});

test('download refreshes a complete 720p list entry and selects the 1080p detail rendition', async () => {
    const input = structuredClone(upstreamVideo);
    input.objectDesc.media[0].spec = [{ fileFormat: 'preview720', width: 720, height: 1280 }];
    const detail = structuredClone(input);
    detail.objectDesc.media[0].spec.push({ fileFormat: 'detail1080', width: 1080, height: 1920 });
    const { api, calls } = mockAPI([idle, page({ object: detail }), envelope({ total: 1 })]);
    await api.startDownload([input]);
    assert.equal(calls[1].url, '/api/channels/feed/profile');
    assert.equal(calls[2].body.videos[0].fileFormat, 'detail1080');
    assert.equal(calls[2].body.videos[0].resolution, '1080×1920');
});

test('download refresh discovers an original URL even when the list already has a playable rendition', async () => {
    const detail = structuredClone(upstreamVideo);
    detail.objectDesc.media[0].fullUrl = 'https://cdn.test/original?sign=%2F+a';
    const { api, calls } = mockAPI([idle, page({ object: detail }), envelope({ total: 1 })]);
    const result = await api.startDownload([upstreamVideo]);
    assert.equal(calls[2].body.videos[0].url, detail.objectDesc.media[0].fullUrl);
    assert.equal(calls[2].body.videos[0].fileFormat, '');
    assert.equal(result.videos[0].downloadMode, 'original');
});

test('detail refresh keeps a previously provided original URL and source dimensions', async () => {
    const input = structuredClone(upstreamVideo);
    Object.assign(input.objectDesc.media[0], { fullUrl: 'https://cdn.test/original?sign=%2F+a', width: 1080, height: 1920 });
    const { api, calls } = mockAPI([idle, page({ object: upstreamVideo }), envelope({ total: 1 })]);
    const result = await api.startDownload([input]);
    assert.equal(calls[2].body.videos[0].url, input.objectDesc.media[0].fullUrl);
    assert.equal(result.videos[0].sourceWidth, 1080);
    assert.equal(result.videos[0].sourceHeight, 1920);
});

test('a failed detail refresh never silently submits an already playable lower rendition', async () => {
    const { api, calls } = mockAPI([idle, page({ errCode: 7, errMsg: '无法核实最新画质' })]);
    await assert.rejects(api.startDownload([upstreamVideo]), { code: 7 });
    assert.deepEqual(calls.map(call => call.url), ['/__wx_channels_api/batch_progress', '/api/channels/feed/profile']);
    assert.equal(api.pendingDownloads.size, 0);
    assert.equal(api.submitting, false);
});

test('selects the complete signed media URL without rewriting signature bytes', () => {
    const input = structuredClone(upstreamVideo);
    input.url = 'https://finder.video.qq.com/stodownload?encfilekey=a%2Bb';
    input.objectDesc.media[0].urlToken = '&token=c%2fd+e&basedata=a%2B%3d&sign=ABC+xyz';
    const video = StudioAPI.normalizeVideo(input);
    assert.equal(video.url, input.objectDesc.media[0].url + input.objectDesc.media[0].urlToken);
    assert.equal(StudioAPI.normalizeVideo(video).url, video.url);
});

test('hydration separates source size from rendition size for the reported download failures', async () => {
    for (const [sourceMB, renditionMB] of [[39.74, 4.52], [200.99, 13.69]]) {
        const input = structuredClone(upstreamVideo);
        const media = input.objectDesc.media[0];
        media.fileSize = Math.round(sourceMB * 1024 * 1024);
        delete media.spec;
        const detail = structuredClone(input);
        detail.objectDesc.media[0].spec = [{ fileFormat: 'xWT111', fileSize: Math.round(renditionMB * 1024 * 1024), bitRate: 2800 }];
        const { api, calls } = mockAPI([idle, page({ object: detail }), envelope({ total: 1 })]);
        const result = await api.startDownload([StudioAPI.normalizeVideo(input)]);
        assert.equal(calls[1].url, '/api/channels/feed/profile', 'a preview URL alone still needs quality metadata');
        const job = calls[2].body.videos[0];
        assert.equal(job.fileFormat, 'xWT111');
        assert.equal(job.size, detail.objectDesc.media[0].spec[0].fileSize);
        assert.notEqual(job.size, media.fileSize, 'the source size must not be attached to a transcoded stream');
        assert.equal(job.url, media.url + media.urlToken + '&X-snsvideoflag=xWT111');
        assert.equal(result.videos[0].downloadMode, 'specific');
        assert.equal(result.videos[0].downloadQuality, '最高可用画质 (xWT111)');
        assert.equal(result.videos[0].sourceSize, media.fileSize);
    }
});

test('a real fullUrl is downloaded as original and retains its source size check', async () => {
    const input = structuredClone(upstreamVideo);
    const media = input.objectDesc.media[0];
    media.fullUrl = 'https://finder.video.qq.com/full?encfilekey=o%2br&sign=%2f+A&token=a%2Bb';
    media.fileSize = Math.round(39.74 * 1024 * 1024);
    const { api, calls } = mockAPI([idle, page({ object: input }), envelope({ total: 1 })]);
    const result = await api.startDownload([StudioAPI.normalizeVideo(input)]);
    const job = calls[2].body.videos[0];
    assert.equal(job.url, media.fullUrl);
    assert.equal(job.fileFormat, '');
    assert.equal(job.size, media.fileSize);
    assert.equal(job.key, media.decodeKey);
    assert.equal(result.videos[0].downloadMode, 'original');
    assert.equal(result.videos[0].downloadQuality, '原始视频');
    assert.equal(calls[1].url, '/api/channels/feed/profile', 'original URLs are refreshed before download too');
});

test('selects the greatest available resolution, then bitrate, then format compatibility', async t => {
    const cases = [
        ['1080p beats 720p xWT111 even with a lower bitrate', [
            { fileFormat: 'xWT111', width: 1280, height: 720, videoBitrate: 8000 },
            { fileFormat: 'xWT128', width: 1920, height: 1080, videoBitrate: 4000 }
        ], 'xWT128'],
        ['4K beats 1080p xWT111', [
            { fileFormat: 'xWT111', width: 1920, height: 1080, bitRate: 8000 },
            { fileFormat: 'xWT4K', width: 3840, height: 2160, bitRate: 6000 }
        ], 'xWT4K'],
        ['portrait resolution uses pixel area, not width alone', [
            { fileFormat: 'xWT111', width: 1920, height: 1080, videoBitrate: 8000 },
            { fileFormat: 'xWTPortrait', width: 1440, height: 2560, videoBitrate: 4000 }
        ], 'xWTPortrait'],
        ['equal resolutions select the higher combined bitrate', [
            { fileFormat: 'xWT111', width: 720, height: 1280, videoBitrate: 4000, audioBitrate: 64 },
            { fileFormat: 'xWT128', width: 1280, height: 720, videoBitrate: 4000, audioBitrate: 128 }
        ], 'xWT128'],
        ['missing dimensions use the known bitrate', [
            { fileFormat: 'xWT111', videoBitrate: 1000, audioBitrate: 128 },
            { fileFormat: 'xWT128', videoBitrate: 4000, audioBitrate: 128 },
            { fileFormat: 'xWT113', bitRate: 3200 }
        ], 'xWT128'],
        ['an unknown resolution cannot displace a known resolution', [
            { fileFormat: 'xWT111', bitRate: 99999 },
            { fileFormat: 'xWT128', width: 1920, height: 1080, bitRate: 2000 }
        ], 'xWT128'],
        ['equal resolution and bitrate retain the compatible xWT111 preference', [
            { fileFormat: 'xWT128', width: 1280, height: 720, bitRate: 2000 },
            { fileFormat: 'xWT111', width: 1280, height: 720, bitRate: 2000 }
        ], 'xWT111'],
        ['unknown metadata retains the compatible xWT111 preference', [
            { fileFormat: 'xWT128' }, { fileFormat: 'xWT111' }, { fileFormat: 'xWT113' }
        ], 'xWT111'],
        ['invalid metadata and the legacy original marker do not invent resolution', [
            { fileFormat: 'original', width: 7680, height: 4320 },
            { fileFormat: 'xWT111', width: -1920, height: -1080, videoBitrate: 'invalid' },
            { fileFormat: 'xWT128', width: '1920', height: '1080', bitRate: '4000' }
        ], 'xWT128'],
        ['observed 720p renditions retain xWT111 without inventing a 1080p stream', [
            { fileFormat: 'xWT111', width: 1256, height: 720, videoBitrate: 2330, audioBitrate: 128 },
            { fileFormat: 'xWT112', width: 1000, height: 576, videoBitrate: 1681, audioBitrate: 128 },
            { fileFormat: 'xWT113', width: 1000, height: 576, videoBitrate: 1235, audioBitrate: 96 },
            { fileFormat: 'xWT156', width: 1256, height: 720, videoBitrate: 1163, audioBitrate: 128 }
        ], 'xWT111']
    ];
    for (const [name, available, expected] of cases) await t.test(name, async () => {
        const input = structuredClone(upstreamVideo);
        input.objectDesc.media[0].spec = available;
        input.objectDesc.media[0].width = 1880;
        input.objectDesc.media[0].height = 1080;
        const { api, calls } = mockAPI([idle, page({ object: input }), envelope({ total: 1 })]);
        const result = await api.startDownload([input]);
        const job = calls[2].body.videos[0];
        assert.equal(job.fileFormat, expected);
        assert.equal(new URL(job.url).searchParams.get('X-snsvideoflag'), expected);
        assert.equal(job.size, 0, 'unknown rendition size is not the source asset size');
        assert.equal(result.videos[0].sourceWidth, 1880);
        assert.equal(result.videos[0].sourceHeight, 1080);
        assert.deepEqual(StudioAPI.normalizeVideo(result.videos[0]), result.videos[0]);
    });
});

test('replaces only the legacy rendition marker, preserving every other signed byte', async () => {
    const input = { id: 'a', key: '18446744073709551613',
        url: 'https://finder.video.qq.com/stodownload?encfilekey=%2f+A&X-snsvideoflag=original&token=a%2Bb&basedata=AA%3d#keep',
        spec: [{ fileFormat: 'xWT111' }], size: 40000000 };
    const { api, calls } = mockAPI([idle, envelope({ total: 1 })]);
    const result = await api.startDownload([input]);
    const job = calls[1].body.videos[0];
    assert.equal(job.url, 'https://finder.video.qq.com/stodownload?encfilekey=%2f+A&token=a%2Bb&basedata=AA%3d&X-snsvideoflag=xWT111#keep');
    assert.equal(job.fileFormat, 'xWT111');
    assert.deepEqual(StudioAPI.normalizeVideo(result.videos[0]), result.videos[0]);
});

test('a preview URL with no original or supported specification fails before enqueuing', async () => {
    const input = structuredClone(upstreamVideo);
    delete input.objectDesc.media[0].spec;
    const { api, calls } = mockAPI([idle, page({ object: input })]);
    await assert.rejects(api.startDownload([input]), { code: 'MISSING_DOWNLOAD_QUALITY' });
    assert.deepEqual(calls.map(call => call.url), ['/__wx_channels_api/batch_progress', '/api/channels/feed/profile']);
    assert.equal(api.pendingDownloads.size, 0);
});

test('rejects already-rounded numerical decrypt keys instead of downloading corrupted media', () => {
    assert.throws(() => StudioAPI.normalizeVideo({ id: 'a', key: 18446744073709551613 }), { code: 'UNSAFE_IDENTIFIER' });
});

test('handles missing metadata without fake titles, durations or media URLs', () => {
    const video = StudioAPI.normalizeVideo({ id: 'a', objectDesc: { description: '仅摘要' } });
    assert.equal(video.url, '');
    assert.equal(video.key, '');
    assert.equal(video.duration, 0);
    assert.equal(video.cover, '');
    assert.equal(video.author, '');
});

test('search uses same-origin routes, both auth headers and signal; nested page shape is normalized', async () => {
    const { api, calls } = mockAPI([page({ objectList: [upstreamVideo], lastBuffer: 'opaque%2F+a' })]);
    const controller = new AbortController();
    const result = await api.searchVideos('纪录片', { signal: controller.signal });
    assert.equal(calls[0].url, '/api/channels/feed/search');
    assert.equal(calls[0].headers['X-Desktop-Token'], 'desktop-secret');
    assert.equal(calls[0].headers['X-Local-Auth'], 'local-secret');
    assert.strictEqual(calls[0].signal, controller.signal);
    assert.equal(result.items[0].title, '保留原始标题');
    assert.deepEqual(result.nextCursor, { lastBuffer: 'opaque%2F+a' });
    assert.equal(result.hasMore, true);
});

test('opaque cursor round-trips through the existing injected decodeURIComponent bridge', async () => {
    const cursor = 'token%broken+/==';
    const { api, calls } = mockAPI([page({ objectList: [upstreamVideo], lastBuffer: cursor })]);
    const result = await api.searchVideos('旅行', { cursor });
    assert.equal(decodeURIComponent(calls[0].body.next_marker), cursor);
    assert.equal(result.hasMore, false, 'same cursor must not loop forever');
});

test('normalizes account infoList and author object pagination', async () => {
    const { api, calls } = mockAPI([
        envelope({ infoList: [{ contact: upstreamVideo.contact }], lastBuffer: '' }),
        page({ object: [upstreamVideo], lastBuffer: 'page2', continueFlag: 0 })
    ]);
    const authors = await api.searchAuthors('作者');
    assert.deepEqual({ name: authors.items[0].name, username: authors.items[0].username }, { name: '示例作者', username: 'creator-1' });
    const result = await api.authorVideos(authors.items[0].username);
    assert.equal(calls[1].url, '/api/channels/contact/feed/list');
    assert.equal(calls[1].body.username, 'creator-1');
    assert.equal(result.items.length, 1);
    assert.equal(result.hasMore, false);
});

test('share resolver deduplicates input, keeps structured partial failures and media keys', async () => {
    const url = 'https://weixin.qq.com/sph/ABC';
    const failure = { inputUrl: 'bad', errorCode: 'invalid_url', error: 'invalid shared feed url' };
    const { api, calls } = mockAPI([envelope({ resolved: [{ inputUrl: url, id: 'a', title: '分享', authorName: '作者', url: 'https://cdn/a?sig=%2B', key: '123', durationMs: 2000 }], failed: [failure] })]);
    const result = await api.resolveLinks([url, url, 'bad']);
    assert.deepEqual(calls[0].body.urls, [url, 'bad']);
    assert.equal(result.items[0].key, '123');
    assert.equal(result.items[0].sourceURL, url);
    assert.deepEqual(result.failed, [failure]);
    assert.deepEqual(result.errors, [{ url: 'bad', message: 'invalid shared feed url', code: 'invalid_url' }]);
});

test('HTTP 200 with nested upstream error is not treated as an empty successful result', async () => {
    const { api } = mockAPI([envelope({ errCode: 7, errMsg: '微信限制请求' }), page({ BaseResponse: { Ret: -3, ErrMsg: '稍后重试' } })]);
    await assert.rejects(api.searchVideos('a'), { message: '微信限制请求', code: 7 });
    await assert.rejects(api.searchAuthors('a'), { message: '稍后重试', code: -3 });
});

test('offline page and invalid JSON are actionable errors', async () => {
    const { api } = mockAPI([
        () => response({ code: 503, message: 'No ready WeChat page is available for search.' }, 503),
        () => ({ ok: true, status: 200, json: async () => { throw new SyntaxError('HTML'); } })
    ]);
    await assert.rejects(api.searchVideos('a'), { code: 'WECHAT_NOT_READY' });
    await assert.rejects(api.status(), { code: 'INVALID_RESPONSE' });
});

test('AbortSignal cancellation stays an AbortError', async () => {
    const controller = new AbortController();
    const api = new StudioAPI({ fetch: async (_url, init) => {
        controller.abort();
        init.signal.throwIfAborted();
    } });
    await assert.rejects(api.searchVideos('a', { signal: controller.signal }), { name: 'AbortError' });
});

test('hydrates missing media before batch download; downloads a repeated selection only once', async () => {
    const { api, calls } = mockAPI([idle, page({ object: upstreamVideo }), envelope({ total: 1, concurrency: 5 })]);
    const summary = { id: upstreamVideo.id, objectNonceId: 'nonce-1', objectDesc: { description: '摘要' } };
    const result = await api.startDownload([summary, summary]);
    assert.equal(calls[1].url, '/api/channels/feed/profile');
    assert.deepEqual(calls[1].body, { object_id: upstreamVideo.id, nonce_id: 'nonce-1', url: '' });
    assert.equal(calls[2].url, '/__wx_channels_api/batch_start');
    assert.equal(calls[2].body.videos.length, 1);
    assert.equal(calls[2].body.videos[0].key, '18446744073709551613');
    assert.equal(calls[2].body.videos[0].durationMs, 12000);
    assert.equal(calls[2].body.videos[0].headers.Origin, 'https://channels.weixin.qq.com');
    assert.equal(result.total, 1);
    assert.equal(result.videos[0].title, '保留原始标题');
    assert.equal(api.pendingDownloads.size, 0);
});

test('concurrent submissions fail explicitly without sending duplicate jobs', async () => {
    let release;
    const gate = new Promise(resolve => { release = resolve; });
    const { api, calls } = mockAPI([() => gate, page({ object: upstreamVideo }), envelope({ total: 1, concurrency: 5 })]);
    const first = api.startDownload([upstreamVideo]);
    await assert.rejects(api.startDownload([upstreamVideo]), { code: 'DOWNLOAD_PENDING' });
    release(response(idle));
    await first;
    assert.equal(calls.filter(call => call.url.endsWith('batch_start')).length, 1);
});

test('does not replace an existing paused batch, and failed submit can be retried', async () => {
    const { api, calls } = mockAPI([
        envelope({ total: 1, running: 0, tasks: [{ id: 'previous', status: 'pending' }] }),
        idle, page({ object: upstreamVideo }), envelope({ total: 1, concurrency: 5 })
    ]);
    await assert.rejects(api.startDownload([upstreamVideo]), { code: 'BATCH_BUSY' });
    assert.equal(api.submitting, false);
    await api.startDownload([upstreamVideo]);
    assert.equal(calls.filter(call => call.url.endsWith('batch_start')).length, 1);
});

test('does not start a download when detail hydration still has no media', async () => {
    const { api, calls } = mockAPI([idle, page({ object: { id: 'a' } })]);
    await assert.rejects(api.startDownload([{ id: 'a', objectNonceId: 'b' }]), { code: 'MISSING_MEDIA_URL' });
    assert.equal(calls.length, 2);
});

test('live streams and picture feeds are not misrepresented as downloadable video', async () => {
    const { api, calls } = mockAPI([]);
    await assert.rejects(api.startDownload([{ id: 'a', objectDesc: { mediaType: 2 } }]), { code: 'UNSUPPORTED_MEDIA' });
    await assert.rejects(api.startDownload([{ id: 'a', type: 'live', url: 'https://cdn/live' }]), { code: 'UNSUPPORTED_MEDIA' });
    assert.equal(calls.length, 0);
});

test('pause/resume/cancel invoke the real engine, with no fake queue status writes', async () => {
    const { api, calls } = mockAPI([envelope({ message: '下载已取消' }), envelope({ pending: 1 }), envelope({ cleared: 1 })]);
    await api.pauseBatch();
    await api.resumeBatch();
    await api.cancelBatch();
    assert.deepEqual(calls.map(call => call.url), ['/__wx_channels_api/batch_cancel', '/__wx_channels_api/batch_resume', '/__wx_channels_api/batch_clear']);
    assert.ok(calls.every(call => call.method === 'POST' && call.headers['X-Desktop-Token']));
});

test('progress preserves backend counts and percentages; no invented paused/running flag', async () => {
    const { api } = mockAPI([envelope({ total: 2, done: 0, failed: 0, running: 1, tasks: [
        { id: 'a', authorName: '作者', status: 'downloading', progress: 41.5, downloadedMB: 8, totalMB: 20 },
        { id: 'b', status: 'pending', progress: 0 }
    ] })]);
    const result = await api.batchProgress();
    assert.equal(result.running, 1);
    assert.equal(result.pending, 1);
    assert.equal(result.tasks[0].progress, 41.5);
    assert.equal(result.tasks[0].author, '作者');
    assert.equal(result.paused, undefined);
    assert.equal(result.isRunning, null, 'older backends do not expose execution state');
});

test('download history separates record IDs from video IDs and retains file paths', async () => {
    const { api, calls } = mockAPI([envelope({ items: [{ id: 'record-id', videoId: 'video-id', author: '作者', title: '已下载', filePath: 'D:\\Videos\\a.mp4', status: 'completed', downloadTime: '2026-09-18T00:00:00Z', duration: 1000 }], total: 30, page: 1, pageSize: 20, totalPages: 2 })]);
    const result = await api.downloads({ query: '旅行' });
    assert.equal(result.items[0].id, 'video-id');
    assert.equal(result.items[0].recordId, 'record-id');
    assert.equal(result.items[0].filePath, 'D:\\Videos\\a.mp4');
    assert.equal(result.items[0].filename, 'a.mp4');
    assert.equal(result.items[0].duration, 1000);
    assert.equal(result.hasMore, true);
    assert.match(calls[0].url, /^\/api\/downloads\?/);
});

test('pagination retains opaque search metadata and forwards it with a cursor object', async () => {
    const { api, calls } = mockAPI([
        page({ objectList: [upstreamVideo], lastBuffer: 'p%2F+', searchId: 'search-opaque' }),
        page({ objectList: [upstreamVideo], lastBuffer: 'p2' })
    ]);
    const firstPage = await api.searchVideos('视频');
    const secondPage = await api.searchVideos('视频', { cursor: firstPage.nextCursor });
    assert.equal(calls[1].body.searchId, 'search-opaque');
    assert.equal(decodeURIComponent(calls[1].body.next_marker), 'p%2F+');
    assert.deepEqual(secondPage.nextCursor, { lastBuffer: 'p2', searchId: 'search-opaque' });
});

test('null lists from the Go API are empty pages, not an invented response shape', async () => {
    const { api } = mockAPI([page({ objectList: null, lastBuffer: '' })]);
    const result = await api.searchVideos('没有结果');
    assert.deepEqual(result.items, []);
    assert.equal(result.nextCursor, null);
});

test('progress preserves explicit execution flags and distinguishes old cores from paused cores', async () => {
    const states = [
        { isRunning: true }, { isRunning: false }, { is_running: true },
        { isRunning: 'false' }, {}, { isRunning: null }
    ];
    const { api } = mockAPI(states.map(state => envelope({ total: 1, running: 0, tasks: [{ id: 'a', status: 'pending' }], ...state })));
    for (const expected of [true, false, true, null, null, null]) {
        const progress = await api.batchProgress();
        assert.equal(progress.isRunning, expected);
        assert.equal(progress.running, 0);
        assert.equal(progress.pending, 1);
    }
});

test('a batch still starting is busy even before an active task appears', async () => {
    const { api, calls } = mockAPI([envelope({ isRunning: true, total: 0, running: 0, tasks: [] })]);
    await assert.rejects(api.startDownload([upstreamVideo]), { code: 'BATCH_BUSY' });
    assert.equal(calls.length, 1);
});

test('following reads the real contactList and followCount with opaque pagination', async () => {
    const { api, calls } = mockAPI([
        page({ contactList: [{ username: 'followed-a', nickname: '我关注的作者', headUrl: 'https://img.test/followed.jpg' }], followCount: 2, continueFlag: 1, lastBuffer: 'opaque%2F+=' }),
        page({ contactList: [{ username: 'followed-b', nickname: '另一位作者' }], followCount: 2, continueFlag: 0, lastBuffer: '' })
    ]);
    const first = await api.following();
    const second = await api.following({ cursor: first.nextCursor });
    assert.equal(calls[0].url, '/api/channels/follow/list');
    assert.deepEqual(calls[0].body, { next_marker: '' });
    assert.equal(first.items[0].name, '我关注的作者');
    assert.equal(first.total, 2);
    assert.equal(first.hasMore, true);
    assert.equal(decodeURIComponent(calls[1].body.next_marker), 'opaque%2F+=');
    assert.equal(second.items[0].username, 'followed-b');
    assert.equal(second.hasMore, false);
});

test('following distinguishes genuinely empty lists, missing totals and unavailable methods', async () => {
    const { api } = mockAPI([
        page({ contactList: [], followCount: 0, continueFlag: 0 }),
        page({ contactList: null, continueFlag: 0 }),
        envelope({ errCode: 501, errMsg: '当前微信页面未提供关注列表能力' })
    ]);
    const empty = await api.following();
    assert.equal(empty.total, 0);
    assert.deepEqual(empty.items, []);
    assert.equal((await api.following()).total, null);
    await assert.rejects(api.following(), /未提供关注列表能力/);
});
