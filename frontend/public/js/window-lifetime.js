// Keep the desktop host tied to the workbench tab in any default browser.
// This bootstrap is deliberately independent from the application's business UI.
(function () {
  'use strict';
  let socket = null;
  let reconnectTimer = null;
  let connecting = false;
  let leaving = false;
  let attempt = 0;

  function reconnect() {
    if (leaving || reconnectTimer) return;
    const delay = Math.min(5000, 500 * (2 ** Math.min(attempt++, 4)));
    reconnectTimer = setTimeout(() => { reconnectTimer = null; connect(); }, delay);
  }

  async function connect() {
    if (leaving || connecting || (socket && (socket.readyState === WebSocket.OPEN || socket.readyState === WebSocket.CONNECTING))) return;
    connecting = true;
    try {
      const controller = new AbortController();
      const timer = setTimeout(() => controller.abort(), 5000);
      let response;
      try { response = await fetch('/desktop/session', { cache: 'no-store', signal: controller.signal }); }
      finally { clearTimeout(timer); }
      if (!response.ok) throw new Error('Desktop session is unavailable');
      const session = await response.json();
      if (!session.windowSocket || !session.token || leaving) return;
      const url = new URL('/desktop/window', location.href);
      url.protocol = location.protocol === 'https:' ? 'wss:' : 'ws:';
      url.searchParams.set('token', session.token);
      const current = new WebSocket(url.href);
      socket = current;
      current.addEventListener('open', () => { if (socket === current) attempt = 0; });
      current.addEventListener('close', () => {
        if (socket !== current) return;
        socket = null;
        reconnect();
      });
      // A failed browser WebSocket also emits close. Do not schedule two retries.
      current.addEventListener('error', () => {});
    } catch (_) {
      reconnect();
    } finally {
      connecting = false;
    }
  }

  window.addEventListener('pagehide', () => {
    leaving = true;
    clearTimeout(reconnectTimer);
    reconnectTimer = null;
    const current = socket;
    socket = null;
    if (current) current.close(1000, 'pagehide');
  });
  window.addEventListener('pageshow', () => { leaving = false; connect(); });
  connect();
})();
