/* Same-origin adapter for the desktop studio. WeChat authentication stays in
 * the existing page bridge; this module only receives the local desktop token. */
const own = (o, k) => o != null && Object.prototype.hasOwnProperty.call(o, k);
const object = value => value && typeof value === 'object' && !Array.isArray(value) ? value : {};
const first = (...values) => values.find(value => value !== undefined && value !== null && value !== '');
const text = (...values) => String(first(...values, '') ?? '');
const number = value => Number.isFinite(Number(value)) ? Number(value) : 0;
const list = value => Array.isArray(value) ? value : [];

class StudioAPIError extends Error {
    constructor(message, code, details) {
        super(message);
        this.name = 'StudioAPIError';
        this.code = code;
        this.details = details;
    }
}

function identifier(value, label) {
    if (typeof value === 'number' && !Number.isSafeInteger(value)) {
        throw new StudioAPIError(`${label}超出安全数字范围，请重新获取视频信息。`, 'UNSAFE_IDENTIFIER');
    }
    return text(value);
}

function friendlyError(message, code, details) {
    message = text(message) || '请求失败，请稍后重试。';
    if (/no (ready|available) (wechat page|client)|WXU.API.*未初始化/i.test(message)) {
        return new StudioAPIError('微信连接尚未就绪，请保持电脑版微信已登录，等待工作台完成连接。', 'WECHAT_NOT_READY', { message, ...details });
    }
    if (/unauthorized|forbidden|invalid.*token/i.test(message)) {
        return new StudioAPIError('工作台连接凭证已失效，请重新打开软件。', 'UNAUTHORIZED', { message, ...details });
    }
    return new StudioAPIError(message, code, details);
}

function checkError(value) {
    if (!value || typeof value !== 'object') return;
    if (value.success === false || (own(value, 'code') && ![0, 200, '0', '200'].includes(value.code))) {
        throw friendlyError(first(value.message, value.error), value.code || 'API_ERROR', { response: value });
    }
    if (own(value, 'errCode') && number(value.errCode) !== 0) {
        throw friendlyError(first(value.errMsg, value.message), value.errCode, { response: value });
    }
    const base = value.BaseResponse || value.baseResponse || value.baseResp;
    if (base && number(first(base.Ret, base.ret)) !== 0) {
        throw friendlyError(first(base.ErrMsg, base.errMsg, base.err_msg, '微信暂时拒绝了请求，请稍后重试。'), first(base.Ret, base.ret), { response: value });
    }
}

// Go envelopes wrap the page's own {errCode,data} response. Some page
// versions add one more data/response layer; check every layer for errors.
function unwrap(value) {
    for (let depth = 0; depth < 8; depth++) {
        checkError(value);
        if (!value || typeof value !== 'object' || Array.isArray(value)) return value;
        if (value.data && typeof value.data === 'object') {
            value = value.data;
        } else if (value.response && typeof value.response === 'object') {
            value = value.response;
        } else return value;
    }
    throw new StudioAPIError('接口返回的嵌套结构无法识别。', 'INVALID_RESPONSE');
}

function normalizedTime(value) {
    if (value === undefined || value === null || value === '') return '';
    if (typeof value === 'number' || /^\d{10,13}$/.test(String(value))) {
        const stamp = Number(value);
        const date = new Date(stamp < 1e12 ? stamp * 1000 : stamp);
        return Number.isNaN(date.getTime()) ? String(value) : date.toISOString();
    }
    return String(value);
}

function durationMs(video, media) {
    const precise = first(video.durationMs, media.durationMs, media.spec && media.spec[0] && media.spec[0].durationMs);
    if (precise !== undefined) return Math.max(0, number(precise));
    if (media.videoPlayLen !== undefined) return Math.max(0, number(media.videoPlayLen) * 1000);
    const value = first(video.duration, media.videoDuration);
    if (typeof value === 'string' && value.includes(':')) {
        return value.split(':').reduce((total, part) => total * 60 + number(part), 0) * 1000;
    }
    return Math.max(0, number(value));
}

function normalizeAuthor(input) {
    const raw = object(input);
    const author = object(first(raw.contact, raw.finderContact, raw));
    const username = text(author.username, author.userName, author.finderUsername, author.authorId);
    return {
        id: identifier(first(username, author.id), '账号 ID'),
        username,
        name: text(author.nickname, author.nickName, author.name, author.authorName),
        avatar: text(author.headUrl, author.headImgUrl, author.avatar, author.avatarUrl, author.avatar_url),
        description: text(author.signature, author.description, author.intro),
        raw: raw.raw || raw
    };
}

function joinVideoURL(base, token) {
    base = text(base).trim();
    token = text(token).trim();
    if (!base || /^https?:\/\//i.test(token)) return token;
    if (!token) return base;
    if (/^[?&]/.test(token)) token = token.slice(1);
    return base + (/[?&]$/.test(base) ? '' : base.includes('?') ? '&' : '?') + token;
}

function bestSpec(specs) {
    let selected = null;
    let bestPixels = -1;
    let bestBitrate = -1;
    for (const spec of list(specs)) {
        const format = text(spec && spec.fileFormat).trim();
        if (!spec || !format || /^original$/i.test(format)) continue;
        const width = Math.max(0, number(spec.width));
        const height = Math.max(0, number(spec.height));
        const pixels = number(width * height);
        const bitrate = Math.max(0, number(spec.videoBitrate)) + Math.max(0, number(spec.audioBitrate))
            || Math.max(0, number(spec.bitRate));
        // Keep this order in sync with the injected page downloader: known
        // resolution first, then bitrate. A format name is only a tie-break.
        if (!selected || pixels > bestPixels || (pixels === bestPixels && (bitrate > bestBitrate
            || (bitrate === bestBitrate && format === 'xWT111' && text(selected.fileFormat).trim() !== 'xWT111')))) {
            selected = spec;
            bestPixels = pixels;
            bestBitrate = bitrate;
        }
    }
    return selected;
}

function sourceDimensions(source, media) {
    for (const [width, height] of [
        [source.sourceWidth, source.sourceHeight],
        [media.fullWidth, media.fullHeight],
        [media.width, media.height],
        [source.fullWidth, source.fullHeight],
        [source.width, source.height]
    ]) {
        if (number(width) > 0 && number(height) > 0) return { sourceWidth: number(width), sourceHeight: number(height) };
    }
    return { sourceWidth: 0, sourceHeight: 0 };
}

function signedVideoURL(...values) {
    let selected = '';
    let bestScore = -1;
    for (const value of values) {
        const candidate = text(value).trim();
        if (!candidate) continue;
        let score = 0;
        try {
            new URL(candidate).searchParams.forEach((value, key) => {
                if (value && key !== 'X-snsvideoflag') score += /^(encfilekey|token|basedata|sign|web|extg|svrbypass|svrnonce)$/.test(key) ? 100 : 1;
            });
        } catch (_) { /* Keep opaque input for the existing backend validator. */ }
        if (score > bestScore) { selected = candidate; bestScore = score; }
    }
    return selected;
}

function specificFormat(video) {
    const format = text(video.fileFormat).trim();
    if (format && !/^original$/i.test(format)) return format;
    const match = text(video.url).match(/[?&]X-snsvideoflag=([^&#]*)/i);
    if (!match) return '';
    let value;
    try { value = decodeURIComponent(match[1]); } catch (_) { return ''; }
    return /^original$/i.test(value) ? '' : value;
}

function hasDownloadQuality(video) {
    return !!(video.fullUrl || bestSpec(video.spec) || specificFormat(video));
}

function downloadQualityInfo(input) {
    const video = normalizeVideo(input);
    const summary = { canDownload: video.canDownload, mode: 'unknown', width: 0, height: 0,
        fileFormat: '', sourceWidth: video.sourceWidth, sourceHeight: video.sourceHeight };
    if (!video.canDownload) return summary;
    // Source dimensions are metadata, not a measurement of an original file.
    if (video.fullUrl) return { ...summary, mode: 'original' };
    const spec = bestSpec(video.spec);
    const format = spec ? text(spec.fileFormat).trim() : specificFormat(video);
    if (!format) return summary;
    return { ...summary, mode: 'specific', fileFormat: format,
        width: spec ? Math.max(0, number(spec.width)) : 0,
        height: spec ? Math.max(0, number(spec.height)) : 0 };
}

// Change only the rendition flag. URLSearchParams serialization would also
// re-encode signed values (%2F, +, etc.) and can invalidate the CDN signature.
function videoURLWithFormat(url, format) {
    const hashAt = url.indexOf('#');
    const fragment = hashAt < 0 ? '' : url.slice(hashAt);
    const source = hashAt < 0 ? url : url.slice(0, hashAt);
    const queryAt = source.indexOf('?');
    const base = queryAt < 0 ? source : source.slice(0, queryAt);
    const query = queryAt < 0 ? [] : source.slice(queryAt + 1).split('&');
    const kept = query.filter(part => !/^X-snsvideoflag=/i.test(part));
    if (format) kept.push('X-snsvideoflag=' + encodeURIComponent(format));
    return base + (kept.length ? '?' + kept.join('&') : '') + fragment;
}

function downloadVideo(video) {
    if (video.fullUrl) {
        return { ...video, url: videoURLWithFormat(video.fullUrl, ''), fileFormat: '',
            size: video.sourceSize, downloadMode: 'original', downloadQuality: '原始视频' };
    }
    const spec = bestSpec(video.spec);
    const format = spec ? text(spec.fileFormat) : specificFormat(video);
    if (!format) {
        throw new StudioAPIError(`微信未提供“${video.title || video.id}”的原始地址或可下载画质，请重新获取详情后重试。`, 'MISSING_DOWNLOAD_QUALITY');
    }
    // media.fileSize is the original asset's size, not the selected stream's
    // size. Only a size attached to this rendition may describe this job.
    const size = spec ? number(first(spec.fileSize, spec.cdnFileSize, spec.size))
        : video.downloadMode === 'specific' ? video.size : 0;
    const quality = spec && number(spec.width) > 0 && number(spec.height) > 0
        ? `${number(spec.width)}×${number(spec.height)}` : format;
    return { ...video, url: videoURLWithFormat(video.url, format), fileFormat: format,
        size, quality, downloadMode: 'specific',
        downloadQuality: `最高可用画质 (${format})${quality === format ? '' : ' · ' + quality}` };
}

function normalizeVideo(input) {
    const raw = object(input);
    const source = object(first(raw.object, raw.finderObject, raw));
    const desc = object(source.objectDesc);
    const original = object(raw.raw);
    const originalDesc = object(object(first(original.object, original.finderObject, original)).objectDesc);
    const media = object(first(list(desc.media)[0], Array.isArray(source.media) ? source.media[0] : source.media, list(originalDesc.media)[0]));
    const contact = normalizeAuthor(source.contact || source.authorInfo || {});
    const baseURL = text(media.url);
    const signedURL = joinVideoURL(baseURL, media.urlToken);
    const fullUrl = [media.fullUrl, media.fullURL, source.fullUrl, source.fullURL].map(value => text(value).trim()).find(value => /^https?:\/\//i.test(value)) || '';
    const size = number(first(source.size, source.fileSize, source.totalSize, media.fileSize, media.cdnFileSize));
    const id = identifier(first(source.videoId, source.id, source.objectId, source.object_id), '视频 ID');
    const key = identifier(first(source.key, source.decryptKey, source.decodeKey, media.decodeKey, media.decryptKey), '解密密钥');
    const mediaType = first(source.mediaType, desc.mediaType);
    const isLive = source.type === 'live' || (source.liveInfo && (source.liveInfo.liveStatus === 1 || source.liveInfo.streamUrl));
    return {
        id,
        title: text(source.title, desc.description, source.description),
        author: typeof source.author === 'string' ? source.author : text(source.authorName, source.nickname, contact.name),
        cover: text(source.cover, source.coverUrl, source.cover_url, source.thumbUrl, media.thumbUrl, media.coverUrl, media.fullThumbUrl),
        url: signedVideoURL(source.videoUrl, source.url, signedURL, joinVideoURL(source.originalUrl, source.urlToken)),
        originalUrl: text(source.originalUrl, media.url),
        urlToken: text(source.urlToken, media.urlToken),
        fullUrl,
        spec: list(first(source.spec, media.spec)).map(spec => ({ ...object(spec) })),
        key,
        duration: durationMs(source, media),
        publishTime: normalizedTime(first(source.publishTime, source.createtime, source.createTime, source.create_time)),
        quality: text(source.quality, source.resolution, media.videoResolution, media.width && media.height ? `${media.width}×${media.height}` : ''),
        nonceId: identifier(first(source.nonceId, source.nonce_id, source.objectNonceId, source.object_nonce_id), '视频标识'),
        authorId: text(source.authorId, contact.username),
        sourceURL: text(source.sourceURL, source.sourceUrl, source.pageURL, source.pageUrl, source.page_url, source.inputUrl),
        headers: { ...object(source.headers) },
        size,
        sourceSize: number(first(source.sourceSize, size)),
        ...sourceDimensions(source, media),
        fileFormat: text(source.fileFormat),
        downloadMode: text(source.downloadMode),
        downloadQuality: text(source.downloadQuality),
        mediaType,
        canDownload: source.canDownload !== false && !isLive && ![2, 9, '2', '9'].includes(mediaType),
        raw: raw.raw || raw
    };
}

function cursorMarker(cursor) {
    return typeof cursor === 'object' && cursor ? text(cursor.lastBuffer, cursor.lastBuff, cursor.next_marker) : text(cursor);
}

function pageOf(payload, kind, previousCursor) {
    const data = unwrap(payload) || {};
    const keys = kind === 'authors' ? ['infoList', 'contactList', 'contacts', 'items'] : ['objectList', 'object', 'feedList', 'items'];
    const values = Array.isArray(data) ? data : keys.map(key => data[key]).find(Array.isArray)
        || (keys.some(key => own(data, key) && data[key] === null) ? [] : undefined);
    if (!values) {
        throw new StudioAPIError('微信返回的数据格式暂不支持，未找到结果列表。', 'INVALID_RESPONSE', { response: payload });
    }
    const cursor = text(data.lastBuffer, data.lastBuff, data.nextMarker, data.next_marker, data.nextCursor);
    const flag = first(data.continueFlag, data.hasMore, data.has_more);
    const stopped = flag === false || flag === 0 || flag === '0';
    const hasMore = values.length > 0 && !!cursor && cursor !== cursorMarker(previousCursor) && !stopped;
    const nextCursor = { lastBuffer: cursor };
    for (const key of ['searchId', 'search_id', 'requestId', 'request_id']) {
        if (own(data, key)) nextCursor[key] = data[key];
        else if (own(previousCursor, key)) nextCursor[key] = previousCursor[key];
    }
    return {
        items: values.map(kind === 'authors' ? normalizeAuthor : normalizeVideo),
        nextCursor: hasMore ? nextCursor : null,
        hasMore,
        raw: payload
    };
}

class StudioAPI {
    constructor(options = {}) {
        this.fetch = options.fetch || (typeof globalThis.fetch === 'function' ? globalThis.fetch.bind(globalThis) : null);
        if (!this.fetch) throw new StudioAPIError('当前环境不支持网络请求。', 'FETCH_UNAVAILABLE');
        this.token = options.token || '';
        this.desktopToken = options.desktopToken || '';
        this.pendingDownloads = new Set();
        this.submitting = false;
    }

    async request(path, options = {}) {
        const headers = { Accept: 'application/json' };
        if (this.token) headers['X-Local-Auth'] = this.token;
        if (this.desktopToken) headers['X-Desktop-Token'] = this.desktopToken;
        const init = { method: options.method || 'GET', headers, signal: options.signal, cache: 'no-store' };
        if (options.body !== undefined) {
            headers['Content-Type'] = 'application/json';
            init.body = JSON.stringify(options.body);
        }
        let response;
        try { response = await this.fetch(path, init); }
        catch (error) {
            if (error.name === 'AbortError' || options.signal && options.signal.aborted) throw error;
            throw new StudioAPIError('无法连接本地下载服务，请检查软件是否仍在运行。', 'NETWORK_ERROR', { cause: error });
        }
        let payload;
        try { payload = await response.json(); }
        catch (error) {
            if (error.name === 'AbortError' || options.signal && options.signal.aborted) throw error;
            throw new StudioAPIError(`下载服务返回了无法识别的响应（HTTP ${response.status}）。`, 'INVALID_RESPONSE');
        }
        if (!response.ok) throw friendlyError(first(payload.message, payload.error, payload.errMsg, `请求失败（HTTP ${response.status}）。`), response.status, { response: payload });
        checkError(payload);
        return payload;
    }

    async status(options = {}) {
        const data = unwrap(await this.request('/api/channels/status', options));
        return { ...data, ready: number(data.schedulable_clients) > 0, raw: data };
    }

    async searchVideos(keyword, options = {}) {
        return this._page('/api/channels/feed/search', { keyword: text(keyword).trim() }, 'videos', options);
    }

    async searchAuthors(keyword, options = {}) {
        return this._page('/api/channels/contact/search', { keyword: text(keyword).trim() }, 'authors', options);
    }

    async following(options = {}) {
        const marker = cursorMarker(options.cursor);
        const response = await this.request('/api/channels/follow/list', {
            method: 'POST',
            body: { next_marker: marker ? encodeURIComponent(marker) : '' },
            signal: options.signal
        });
        const data = unwrap(response);
        const totalValue = first(data.followCount, data.follow_count);
        const pagePayload = !own(data, 'contactList') && totalValue !== undefined && number(totalValue) === 0 ? { ...data, contactList: [] } : response;
        const page = pageOf(pagePayload, 'authors', options.cursor);
        return { ...page, total: totalValue === undefined ? null : number(totalValue) };
    }

    async authorVideos(username, options = {}) {
        return this._page('/api/channels/contact/feed/list', { username: text(username).trim() }, 'videos', options);
    }

    async _page(path, fields, kind, options) {
        if (!Object.values(fields)[0]) throw new StudioAPIError('请输入搜索关键词或选择账号。', 'MISSING_QUERY');
        // The injected bridge decodeURIComponent()s next_marker. Encode
        // exactly once here so opaque cursors containing %/+ remain intact.
        const marker = cursorMarker(options.cursor);
        const body = { ...fields, next_marker: marker ? encodeURIComponent(marker) : '', page_size: options.pageSize || 20, page: options.page || 1 };
        // Preserve actual upstream continuation metadata. The current Go
        // bridge consumes next_marker only; newer bridges can forward these.
        for (const key of ['searchId', 'search_id', 'requestId', 'request_id']) {
            if (own(options.cursor, key)) body[key] = options.cursor[key];
        }
        const response = await this.request(path, { method: 'POST', body, signal: options.signal });
        return pageOf(response, kind, options.cursor);
    }

    async resolveLinks(urls, options = {}) {
        const values = Array.isArray(urls) ? urls : text(urls).split(/\s+/);
        const unique = [...new Set(values.map(value => text(value).trim()).filter(Boolean))];
        if (!unique.length) throw new StudioAPIError('请先粘贴视频号分享链接。', 'MISSING_URL');
        if (unique.length > 50) throw new StudioAPIError('一次最多解析 50 条分享链接。', 'TOO_MANY_URLS');
        const data = unwrap(await this.request('/api/channels/share/resolve', { method: 'POST', body: { urls: unique }, signal: options.signal }));
        if (!Array.isArray(data.resolved) || !Array.isArray(data.failed)) throw new StudioAPIError('分享链接解析响应不完整。', 'INVALID_RESPONSE');
        const items = data.resolved.map(normalizeVideo);
        return { items, resolved: items, failed: data.failed,
            errors: data.failed.map(item => ({ url: text(item.inputUrl), message: friendlyError(item.error, item.errorCode).message, code: item.errorCode })), raw: data };
    }

    async videoDetail(input, options = {}) {
        const video = typeof input === 'string' ? normalizeVideo({ sourceURL: input }) : normalizeVideo(input);
        if (!video.sourceURL && (!video.id || !video.nonceId)) {
            throw new StudioAPIError('该结果缺少视频详情标识，请改用它的分享链接重试。', 'MISSING_VIDEO_ID');
        }
        const body = { object_id: video.id, nonce_id: video.nonceId, url: video.sourceURL };
        const data = unwrap(await this.request('/api/channels/feed/profile', { method: 'POST', body, signal: options.signal }));
        const detail = normalizeVideo(data.object || data);
        return { ...video, ...detail, id: detail.id || video.id, title: detail.title || video.title, author: detail.author || video.author,
            cover: detail.cover || video.cover, url: detail.url || video.url, key: detail.key || video.key,
            nonceId: detail.nonceId || video.nonceId, authorId: detail.authorId || video.authorId,
            sourceURL: detail.sourceURL || video.sourceURL, headers: { ...video.headers, ...detail.headers },
            duration: detail.duration || video.duration, publishTime: detail.publishTime || video.publishTime,
            quality: detail.quality || video.quality, size: detail.size || video.size,
            sourceSize: detail.sourceSize || video.sourceSize, fullUrl: detail.fullUrl || video.fullUrl,
            sourceWidth: detail.sourceWidth || video.sourceWidth, sourceHeight: detail.sourceHeight || video.sourceHeight,
            spec: detail.spec.length ? detail.spec : video.spec,
            fileFormat: detail.fileFormat || video.fileFormat,
            originalUrl: detail.originalUrl || video.originalUrl, urlToken: detail.urlToken || video.urlToken };
    }

    async startDownload(inputs, options = {}) {
        if (this.submitting) throw new StudioAPIError('下载任务正在提交，请勿重复点击。', 'DOWNLOAD_PENDING');
        const unique = new Map();
        for (const input of list(inputs)) {
            const video = normalizeVideo(input);
            const identity = video.id || video.url || video.sourceURL;
            if (!identity) throw new StudioAPIError('视频缺少下载所需的信息。', 'MISSING_VIDEO_ID');
            if (!video.canDownload) throw new StudioAPIError('该条内容不是可下载的视频。', 'UNSUPPORTED_MEDIA');
            unique.set(identity, video);
        }
        if (!unique.size) throw new StudioAPIError('请先选择视频。', 'EMPTY_SELECTION');
        this.submitting = true;
        for (const id of unique.keys()) this.pendingDownloads.add(id);
        try {
            const state = await this.batchProgress({ signal: options.signal });
            if (state.isRunning === true || state.running > 0 || state.tasks.some(task => ['pending', 'downloading'].includes(task.status))) {
                throw new StudioAPIError('当前还有未完成的下载，请先继续或取消当前任务。', 'BATCH_BUSY');
            }
            const videos = [];
            for (let video of unique.values()) {
                if (options.signal && options.signal.aborted) options.signal.throwIfAborted();
                // Lists can carry only preview renditions. Refresh every identifiable
                // video before choosing the best stream, even when 720p is already
                // downloadable. A failed refresh must fail submission, not silently
                // claim that stale preview metadata is the highest available quality.
                const canRefreshDetails = !!(video.sourceURL || (video.id && video.nonceId));
                const needsDetails = canRefreshDetails || (!video.url && !video.fullUrl) || !hasDownloadQuality(video)
                    || (!video.key && /[?&]encfilekey=/i.test(video.fullUrl || video.url));
                if (needsDetails) {
                    if (!hasDownloadQuality(video) && !video.sourceURL && (!video.id || !video.nonceId)) {
                        throw new StudioAPIError('该结果缺少可下载画质和详情标识，请粘贴该视频的分享链接重新解析。', 'MISSING_DOWNLOAD_QUALITY');
                    }
                    video = await this.videoDetail(video, { signal: options.signal });
                }
                if (!video.url && !video.fullUrl) throw new StudioAPIError(`未获取到“${video.title || video.id}”的媒体地址，请重新搜索或解析分享链接。`, 'MISSING_MEDIA_URL');
                if (!video.canDownload) throw new StudioAPIError('该条内容不是可下载的视频。', 'UNSUPPORTED_MEDIA');
                video = downloadVideo(video);
                if (!video.key && /[?&]encfilekey=/i.test(video.url)) throw new StudioAPIError('未获取到视频解密密钥，请重新解析后再下载。', 'MISSING_DECRYPT_KEY');
                videos.push(video);
            }
            const body = {
                videos: videos.map(video => ({
                    id: video.id || video.sourceURL || video.url, title: video.title || video.id,
                    authorName: video.author, cover: video.cover, url: video.url, key: video.key,
                    headers: { Origin: 'https://channels.weixin.qq.com', Referer: 'https://channels.weixin.qq.com/web/pages/feed', ...video.headers },
                    sourceUrl: video.sourceURL || 'https://channels.weixin.qq.com/web/pages/feed',
                    durationMs: video.duration, createTime: video.publishTime, resolution: video.quality,
                    size: video.size, fileFormat: video.fileFormat
                })),
                forceRedownload: !!options.forceRedownload, pageSource: 'studio'
            };
            const raw = unwrap(await this.request('/__wx_channels_api/batch_start', { method: 'POST', body, signal: options.signal }));
            return { total: number(raw.total), concurrency: number(raw.concurrency), videos, raw };
        } finally {
            this.submitting = false;
            for (const id of unique.keys()) this.pendingDownloads.delete(id);
        }
    }

    async batchProgress(options = {}) {
        const raw = unwrap(await this.request('/__wx_channels_api/batch_progress', options));
        const tasks = list(raw.tasks).map(task => ({
            id: text(task.id), title: text(task.title), author: text(task.authorName, task.author),
            status: text(task.status), progress: Math.max(0, Math.min(100, number(task.progress))),
            downloadedMB: number(task.downloadedMB), totalMB: number(task.totalMB), error: text(task.error), raw: task
        }));
        const isRunning = typeof raw.isRunning === 'boolean' ? raw.isRunning
            : typeof raw.is_running === 'boolean' ? raw.is_running : null;
        return { total: number(raw.total), done: number(raw.done), failed: number(raw.failed), running: number(raw.running), isRunning,
            pending: tasks.filter(task => task.status === 'pending').length, tasks, raw };
    }

    async pauseBatch(options = {}) {
        return unwrap(await this.request('/__wx_channels_api/batch_cancel', { method: 'POST', body: {}, signal: options.signal }));
    }

    async resumeBatch(options = {}) {
        return unwrap(await this.request('/__wx_channels_api/batch_resume', { method: 'POST', body: { forceRedownload: !!options.forceRedownload }, signal: options.signal }));
    }

    async cancelBatch(options = {}) {
        return unwrap(await this.request('/__wx_channels_api/batch_clear', { method: 'POST', body: {}, signal: options.signal }));
    }

    async downloads(options = {}) {
        const query = new URLSearchParams({ page: text(options.page || 1), pageSize: text(options.pageSize || 20), sortBy: 'download_time', sortDesc: 'true' });
        if (options.query) query.set('query', options.query);
        if (options.status) query.set('status', options.status);
        const raw = unwrap(await this.request(`/api/downloads?${query}`, { signal: options.signal }));
        return { items: list(raw.items).map(record => ({ ...normalizeVideo(record), recordId: text(record.id),
            filePath: text(record.filePath), filename: text(record.filePath).split(/[\\/]/).pop(), relativePath: text(record.relativePath), status: text(record.status),
            downloadTime: text(record.downloadTime), error: text(record.errorMessage) })),
            total: number(raw.total), page: number(raw.page), pageSize: number(raw.pageSize),
            hasMore: number(raw.page) < number(raw.totalPages), raw };
    }
}

StudioAPI.normalizeVideo = normalizeVideo;
StudioAPI.normalizeAuthor = normalizeAuthor;
StudioAPI.downloadQualityInfo = downloadQualityInfo;
StudioAPI.describeDownloadQuality = input => {
    const video = normalizeVideo(input);
    if (!video.canDownload) return '此类型暂不支持视频下载';
    return hasDownloadQuality(video) ? downloadVideo(video).downloadQuality : '下载前获取可用画质';
};
StudioAPI.Error = StudioAPIError;

export { StudioAPIError };
export default StudioAPI;
