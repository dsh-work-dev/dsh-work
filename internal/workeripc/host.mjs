// Launch-only carrier for the published DSH webServer service. Route matching,
// index injection, authentication and plugin ownership remain upstream-owned.
import {createRequire} from 'node:module';
import {readFileSync} from 'node:fs';
import {pathToFileURL} from 'node:url';
import {createServer} from 'node:http';
import {openPrivateSocket} from './native-socket.mjs';
import {createHmac, timingSafeEqual} from 'node:crypto';

const config = JSON.parse(readFileSync(new URL('./connection.json', import.meta.url), 'utf8'));
const require = createRequire(config.runtimeExecutable);
const {WebServer} = await import(pathToFileURL(require.resolve('@deepseek-ai/dsh-host-webserver')).href);
const {Service} = await import(pathToFileURL(require.resolve('@deepseek-ai/cordis')).href);

export default class PipeWebServer extends WebServer {
  async [Service.init]() {
    // The DSH web app calls the base getOrigin() while announcing readiness.
    // This carrier has no TCP listener, but its HTTP routing identity is port 1.
    this.listenedPort = 1;
    const sockets = new Set(), timers = new Set();
    let stopped = false;
    const handle = async (req, res) => {
      const target = new URL(req.url ?? '/', 'http://x');
      const responder = this.responderFor(target.pathname);
      if (responder === undefined) { res.writeHead(404).end(); return; }
      const abort = new AbortController();
      const cleanup = () => { res.off('close', onClose); res.off('finish', cleanup); };
      const onClose = () => { abort.abort(); cleanup(); };
      res.once('close', onClose);
      res.once('finish', cleanup);
      try {
        const request = { headers: req.headers, method: req.method, url: target, transport: 'http', signal: abort.signal, socket: req.socket };
        const admission = this.authorize(request, responder.auth);
        if (abort.signal.aborted || request.socket?.destroyed) return;
        if (admission.kind === 'deny') {
          res.writeHead(admission.status, { 'Cache-Control': 'no-store' });
          res.end(admission.status === 401 ? 'unauthorized' : admission.status === 503 ? 'authentication unavailable' : 'forbidden');
          return;
        }
        if ('resource' in responder) await this.serveResource(req, res, target, responder.resource, abort.signal, admission.peer);
        else await responder.handler(req, res, admission.peer);
      } finally {
        if (res.writableEnded || abort.signal.aborted) cleanup();
      }
    };
    const server = createServer(async (req, res) => {
      try {
        await this.ctx.waterfall(this, 'webserver/request', req, res, () => handle(req, res));
      } catch (error) {
        // A responder can throw a URL or credentials. Report the failure class,
        // not its message, request target, headers or response body.
        const kind = error instanceof TypeError ? 'TypeError' : error instanceof RangeError ? 'RangeError' : 'Error';
        this.ctx.logger.warn(new Error(`dsh-work pipe HTTP responder failed (${kind})`));
        if (res.headersSent) res.destroy();
        else res.writeHead(500).end();
      }
    });
    server.on('upgrade', (req, socket, head) => {
      const onError = () => socket.destroy();
      socket.on('error', onError);
      socket.once('close', () => {
        socket.off('error', onError);
        this.upgradedSockets?.delete(socket);
      });
      let target, route;
      try {
        target = new URL(req.url ?? '/', 'http://127.0.0.1:1');
        route = this.upgrades.get(target.pathname);
      } catch { socket.destroy(); return; }
      if (!route) { socket.destroy(); return; }
      this.upgradedSockets?.add(socket);
      const abort = new AbortController();
      socket.once('close', () => abort.abort());
      try {
        const admission = this.authorize({
          headers: req.headers,
          method: req.method,
          url: target,
          transport: 'upgrade',
          signal: abort.signal,
          socket,
        }, route.auth);
        if (abort.signal.aborted || socket.destroyed) return;
        if (admission.kind === 'deny') {
          const reason = { 401: 'Unauthorized', 403: 'Forbidden', 503: 'Service Unavailable' }[admission.status] ?? 'Forbidden';
          const body = reason.toLowerCase();
          socket.end(`HTTP/1.1 ${String(admission.status)} ${reason}\r\nConnection: close\r\nCache-Control: no-store\r\nContent-Type: text/plain; charset=utf-8\r\nContent-Length: ${String(Buffer.byteLength(body))}\r\n\r\n${body}`);
          return;
        }
        Promise.resolve().then(() => this.ctx.waterfall(this, 'webserver/upgrade', req, socket, head, admission.peer, async () => {
          if (!socket.destroyed) await route.handler(req, socket, head, admission.peer);
        })).catch(() => socket.destroy());
      } catch { socket.destroy(); }
    });
    const retry = () => {
      if (!stopped) { const timer = setTimeout(() => { timers.delete(timer); open(); }, 100); timers.add(timer); }
    };
    const open = async () => {
      if (stopped) return;
      let socket;
      try { socket = await openPrivateSocket(config, () => stopped); }
      catch { retry(); return; }
      if (!socket) return;
      if (stopped) { socket.destroy(); return; }
      sockets.add(socket);
      socket.setTimeout(3000, () => socket.destroy());
      socket.on('error', () => socket.destroy());
      socket.once('close', () => {
        sockets.delete(socket);
        retry();
      });
      let bytes = Buffer.alloc(0), nonce;
      const mac = role => createHmac('sha256', config.token).update(role).update(nonce).digest();
      const handshake = chunk => {
        bytes = Buffer.concat([bytes, chunk]);
        if (!nonce && bytes.length >= 32) {
          nonce = bytes.subarray(0,32); bytes = bytes.subarray(32);
          socket.write(mac('worker'));
        }
        if (nonce && bytes.length >= 32) {
          if (!timingSafeEqual(bytes.subarray(0,32),mac('host'))) { socket.destroy(); return; }
          socket.pause();
          socket.off('data',handshake);
          socket.setTimeout(0);
          const rest = bytes.subarray(32);
          if (rest.length) socket.unshift(rest);
          server.emit('connection',socket);
          socket.resume();
        }
      };
      socket.on('data',handshake);
    };
    for (let i=0;i<16;i++) open();
    this.ctx.effect(() => () => {
      stopped=true;
      for (const timer of timers) clearTimeout(timer);
      for (const socket of sockets) socket.destroy();
      server.closeAllConnections();
    }, 'dsh-work.pipe');
  }
}
