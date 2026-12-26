// cf_helper.cjs — headless-browser fetch bridge for mimao comic sources.
//
// Protocol: newline-delimited JSON over stdin/stdout.
//   in : {"url","method","headers":{"k":"v"},"bodyB64","timeoutMs"}
//   out: {"status","headers","bodyB64","url"} or {"error"}
//
// It drives the *existing* Playwright Chromium binary with Playwright's
// APIRequestContext (no CORS, shares browser cookies), so Cloudflare/gatekeeper
// challenges are solved once per host by warming up a real tab, then all
// requests reuse the clearance cookies.
//
// Paths come from the environment (set by the Go side):
//   PW_CORE      absolute path to a playwright-core module directory
//   CHROME_PATH  absolute path to a Chromium/Chrome binary
//   HEADLESS     "1" (default) / "0"
'use strict';

const pw = require(process.env.PW_CORE);
const { chromium } = pw;

const EXE = process.env.CHROME_PATH;
const HEADLESS = process.env.HEADLESS !== '0';
const UA =
  process.env.BROWSER_UA ||
  'Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36';

let browserPromise = null;
let contextPromise = null;
const warmed = new Set();

function logErr(...a) {
  process.stderr.write('[cf_helper] ' + a.join(' ') + '\n');
}

async function getBrowser() {
  if (!browserPromise) {
    const args = ['--no-sandbox', '--disable-dev-shm-usage', '--disable-gpu'];
    const proxy = process.env.HTTPS_PROXY || process.env.HTTP_PROXY || process.env.ALL_PROXY;
    if (proxy) args.push('--proxy-server=' + proxy);
    browserPromise = chromium.launch({
      executablePath: EXE,
      headless: HEADLESS,
      args,
    });
  }
  return browserPromise;
}

async function getContext() {
  if (!contextPromise) {
    contextPromise = (async () => {
      const b = await getBrowser();
      return b.newContext({ userAgent: UA, locale: 'zh-CN', ignoreHTTPSErrors: true });
    })();
  }
  return contextPromise;
}

function hostOf(u) {
  try {
    return new URL(u).host;
  } catch (e) {
    return null;
  }
}

// warmHost opens the origin root in a real tab so a Cloudflare/gatekeeper
// challenge (if any) can run and deposit clearance cookies into the context.
async function warmHost(ctx, url) {
  const host = hostOf(url);
  if (!host || warmed.has(host)) return;
  warmed.add(host);
  let page;
  try {
    page = await ctx.newPage();
    const origin = new URL(url).origin + '/';
    await page.goto(origin, { waitUntil: 'domcontentloaded', timeout: 30000 }).catch(() => {});
    // Give a JS challenge time to run and set cookies.
    await page.waitForTimeout(5000);
  } finally {
    if (page) await page.close().catch(() => {});
  }
}

function looksChallenge(status, bodyText) {
  if (status !== 403 && status !== 503) return false;
  const t = bodyText || '';
  return (
    t.includes('Just a moment') ||
    t.includes('_cf_chl_opt') ||
    t.includes('challenge-platform') ||
    t.includes('__gatekeeper_challenge') ||
    t.includes('challenge_required')
  );
}

async function doFetch(req) {
  const ctx = await getContext();
  await warmHost(ctx, req.url);
  const method = (req.method || 'GET').toUpperCase();
  const headers = req.headers || {};
  const data = req.bodyB64 ? Buffer.from(req.bodyB64, 'base64') : undefined;
  const timeout = req.timeoutMs && req.timeoutMs > 0 ? req.timeoutMs : 30000;

  let lastErr;
  for (let attempt = 0; attempt < 3; attempt++) {
    try {
      const r = await ctx.request.fetch(req.url, {
        method,
        headers,
        data,
        timeout,
        failOnStatusCode: false,
        maxRedirects: 10,
      });
      const buf = await r.body();
      const text = buf.toString('utf8');
      if (looksChallenge(r.status(), text) && attempt < 2) {
        // Re-warm and retry (clearance may have arrived late).
        warmed.delete(hostOf(req.url));
        await warmHost(ctx, req.url);
        continue;
      }
      return {
        status: r.status(),
        headers: r.headers(),
        bodyB64: buf.toString('base64'),
        url: r.url(),
      };
    } catch (e) {
      lastErr = e && e.message ? e.message : String(e);
      await new Promise((res) => setTimeout(res, 700));
    }
  }
  return { error: lastErr || 'browser fetch failed' };
}

let queue = Promise.resolve();
function enqueue(req, out) {
  queue = queue.then(async () => {
    try {
      out(await doFetch(req));
    } catch (e) {
      out({ error: e && e.message ? e.message : String(e) });
    }
  });
}

let buf = '';
process.stdin.setEncoding('utf8');
process.stdin.on('data', (chunk) => {
  buf += chunk;
  let nl;
  while ((nl = buf.indexOf('\n')) >= 0) {
    const line = buf.slice(0, nl).trim();
    buf = buf.slice(nl + 1);
    if (!line) continue;
    let req;
    try {
      req = JSON.parse(line);
    } catch (e) {
      process.stdout.write(JSON.stringify({ error: 'bad json' }) + '\n');
      continue;
    }
    enqueue(req, (resp) => process.stdout.write(JSON.stringify(resp) + '\n'));
  }
});

process.stdin.on('end', async () => {
  try {
    if (browserPromise) (await browserPromise).close();
  } finally {
    process.exit(0);
  }
});
