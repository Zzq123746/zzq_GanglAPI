// Untrusted markup is confined to an opaque-origin frame. Never load file://
// URLs or give the frame handles, credentials, bindings or network access.
const { chromium } = require('playwright-core')
const fs = require('node:fs')
const { once } = require('node:events')
const { spawn } = require('node:child_process')
const { setTimeout: delay } = require('node:timers/promises')
const fps = 18
const seconds = 6
// Save the exact JPEGs sent to the encoder, indexed by output frame.
// The repair worker only needs the clip, so it leaves the sample list empty.
const samples = new Set((process.env.QUALITY_SAMPLES || '').split(',').filter(Boolean).map(Number))
async function main() {
  const source = fs.readFileSync(0, 'utf8')
  const browser = await chromium.launch({
    executablePath: process.env.QUALITY_CHROMIUM || '/usr/bin/chromium',
    args: [
      '--disable-gpu',
      '--disable-extensions',
      '--disable-background-networking',
      '--disable-dev-shm-usage',
      '--disable-sync',
      '--disable-breakpad',
      '--host-resolver-rules=MAP * ~NOTFOUND',
      '--force-webrtc-ip-handling-policy=disable_non_proxied_udp',
      '--js-flags=--max-old-space-size=128'
    ]
  })
  const guard = setTimeout(() => {
    void browser.close()
  }, 52000)
  let ff
  try {
    const context = await browser.newContext({
      offline: true,
      acceptDownloads: false,
      serviceWorkers: 'block',
      reducedMotion: 'no-preference',
      viewport: { width: 960, height: 640 },
      permissions: []
    })
    await context.route('**/*', (route) => route.abort())
    await context.routeWebSocket('**/*', (socket) => socket.close())
    const page = await context.newPage()
    page.setDefaultTimeout(5000)
    await page.setContent(
      `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; frame-src 'self' about:; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; font-src data:; base-uri 'none'; form-action 'none'; object-src 'none'"><style>*{margin:0;border:0}iframe{width:100vw;height:100vh;display:block}</style><iframe sandbox="allow-scripts"></iframe>`
    )
    await page.locator('iframe').evaluate((f, html) => {
      f.srcdoc = html
    }, source)
    await page.frameLocator('iframe').locator('body').waitFor({ state: 'attached' })
    ff = spawn(
      'ffmpeg',
      [
        '-loglevel',
        'error',
        '-threads',
        '1',
        '-f',
        'image2pipe',
        '-framerate',
        String(fps),
        '-vcodec',
        'mjpeg',
        '-i',
        '-',
        '-an',
        '-c:v',
        'libx264',
        '-threads',
        '2',
        '-pix_fmt',
        'yuv420p',
        '-crf',
        '24',
        '-movflags',
        '+faststart',
        'clip.mp4'
      ],
      { stdio: ['pipe', 'ignore', 'inherit'] }
    )
    const done = once(ff, 'close')
    ff.stdin.on('error', () => {})
    // Keep the sandbox on the native browser timeline. Pausing Playwright's
    // clock can freeze requestAnimationFrame inside srcdoc while SVG continues.
    // Absolute deadlines include capture/encoding time in each frame budget.
    let first
    let unchanged = samples.size > 0
    const start = performance.now()
    for (let i = 0; i < fps * seconds; i++) {
      const wait = start + (i + 1) * 1000 / fps - performance.now()
      if (wait > 0) await delay(wait)
      const frame = await page.screenshot({ type: 'jpeg', quality: 86, timeout: 4000 })
      if (i === 12) fs.writeFileSync('poster.jpg', frame)
      if (samples.has(i)) fs.writeFileSync(`sample-${i}.jpg`, frame)
      if (unchanged) {
        first ??= frame
        unchanged = first.equals(frame)
      }
      if (ff.stdin.destroyed) throw Error('encoder closed')
      if (!ff.stdin.write(frame)) await once(ff.stdin, 'drain')
    }
    if (unchanged) fs.writeFileSync('static', '1')
    ff.stdin.end()
    if ((await done)[0] !== 0) throw Error('encoding failed')
  } finally {
    clearTimeout(guard)
    if (ff && ff.exitCode === null) ff.kill()
    await browser.close()
  }
}
main().catch((err) => {
  console.error(err.message)
  process.exitCode = 1
})
