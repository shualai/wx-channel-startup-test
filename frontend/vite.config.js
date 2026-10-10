import { fileURLToPath, URL } from 'node:url';
import { defineConfig, loadEnv } from 'vite';
import vue from '@vitejs/plugin-vue';

function desktopProxy(origin) {
  if (!origin) return undefined;
  const target = new URL(origin);
  if (target.protocol !== 'http:' || target.hostname !== '127.0.0.1' || !target.port || target.pathname !== '/' || target.search || target.hash || target.username || target.password) {
    throw new Error('WX_STUDIO_ORIGIN must be the desktop host origin, such as http://127.0.0.1:<port>.');
  }
  const options = {
    target: target.origin,
    changeOrigin: true,
    ws: true,
    configure(proxy) {
      // The desktop host deliberately accepts only its own origin.
      const forwardOrigin = (request) => {
        request.setHeader('Origin', target.origin);
        request.removeHeader('Sec-Fetch-Site');
      };
      proxy.on('proxyReq', forwardOrigin);
      proxy.on('proxyReqWs', forwardOrigin);
    },
  };
  return { '/desktop': options, '/api': options, '/__wx_channels_api': options, '/ws': options };
}

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), 'WX_');
  return {
    plugins: [vue()],
    base: '/',
    server: {
      host: '127.0.0.1',
      port: 5173,
      strictPort: true,
      proxy: desktopProxy(env.WX_STUDIO_ORIGIN),
    },
    build: {
      target: 'es2018',
      outDir: 'dist',
      emptyOutDir: true,
      assetsDir: 'studio-assets',
      rolldownOptions: {
        input: fileURLToPath(new URL('./studio.html', import.meta.url)),
      },
    },
  };
});
