// Run with the same Chromium, Playwright and FFmpeg as the production renderer.
// docker run --rm -i --network none --user 1000:1000 --entrypoint node IMAGE \
//   - /app/resources/pelican/render.cjs < backend/scripts/test-pelican-render.cjs
const assert = require('node:assert/strict')
const { execFileSync } = require('node:child_process')
const fs = require('node:fs')
const os = require('node:os')
const path = require('node:path')

const renderer = process.argv[2] || path.join(__dirname, '../resources/pelican/render.cjs')
const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'pelican-motion-'))
const html = `<!doctype html>
<style>
body { margin: 0 }
svg { display: block }
#css { animation: move 1.5s linear infinite alternate }
@keyframes move { to { transform: translateX(800px) } }
</style>
<svg xmlns="http://www.w3.org/2000/svg" width="960" height="512">
  <rect x="40" y="24" width="64" height="80"/>
  <rect id="css" x="40" y="152" width="64" height="80"/>
  <rect x="40" y="280" width="64" height="80">
    <animate attributeName="x" values="40;840;40" dur="3s" repeatCount="indefinite"/>
  </rect>
  <rect id="raf" x="40" y="408" width="64" height="80"/>
</svg>
<canvas width="960" height="128"></canvas>
<script>
const rect = document.querySelector('#raf')
const ctx = document.querySelector('canvas').getContext('2d')
const position = t => 40 + (t % 1700) * 0.47
function draw(t) {
  rect.setAttribute('x', position(t))
  requestAnimationFrame(draw)
}
requestAnimationFrame(draw)
setInterval(() => {
  ctx.clearRect(0, 0, 960, 128)
  ctx.fillRect(position(performance.now()), 24, 64, 80)
}, 30)
</script>`

try {
  execFileSync(process.execPath, [renderer], { cwd: dir, input: html, timeout: 60000 })
  assert.ok(fs.statSync(path.join(dir, 'poster.jpg')).size > 0)
  // Inspect the decoded video itself. Packet counts or varying JPEG checksums
  // cannot tell whether the animated shapes have actually moved.
  const pixels = execFileSync('ffmpeg', [
    '-v', 'error', '-i', 'clip.mp4', '-vf', 'scale=96:60', '-pix_fmt', 'gray', '-f', 'rawvideo', '-'
  ], { cwd: dir })
  const frameSize = 96 * 60
  assert.equal(pixels.length, 108 * frameSize)
  const bands = ['static', 'CSS', 'SVG', 'requestAnimationFrame', 'canvas/performance.now']
  for (const [i, name] of bands.entries()) {
    const positions = []
    for (let frame = 0; frame < 108; frame++) {
      const start = frame * frameSize + (i * 12 + 6) * 96
      const x = pixels.subarray(start, start + 96).findIndex(value => value < 100)
      assert.ok(x >= 0, name + ' missing from frame ' + frame)
      positions.push(x)
    }
    for (const half of [positions.slice(0, 54), positions.slice(54)]) {
      const range = Math.max(...half) - Math.min(...half)
      assert.ok(i === 0 ? range <= 1 : range >= 40, name + ' motion range: ' + range)
    }
    console.log(name, 'distinct positions:', new Set(positions).size)
  }
} finally {
  fs.rmSync(dir, { recursive: true, force: true })
}
