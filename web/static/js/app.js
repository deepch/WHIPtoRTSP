// WHIPtoRTSP pages: copy buttons, the live status of a stream, and a
// WHIP publisher for the browser's camera.
'use strict';

const $ = (id) => document.getElementById(id);
const page = document.body.dataset.page;

// Copy buttons next to URLs and commands.
document.addEventListener('click', async (e) => {
  const btn = e.target.closest('[data-copy]');
  if (!btn) return;
  const text = btn.parentElement.querySelector('[data-copy-text]').textContent.trim();
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    const r = document.createRange();
    r.selectNodeContents(btn.parentElement.querySelector('[data-copy-text]'));
    getSelection().removeAllRanges();
    getSelection().addRange(r);
    document.execCommand('copy');
  }
  btn.classList.add('text-emerald-600');
  setTimeout(() => btn.classList.remove('text-emerald-600'), 900);
});

function fmtRate(bitsPerSecond) {
  if (bitsPerSecond >= 1e6) return (bitsPerSecond / 1e6).toFixed(1) + ' Mbit/s';
  return Math.round(bitsPerSecond / 1e3) + ' kbit/s';
}

function fmtUptime(ms) {
  const s = Math.floor(ms / 1000), h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60;
  const pad = (n) => String(n).padStart(2, '0');
  return (h ? h + ':' + pad(m) : m) + ':' + pad(s % 60);
}

// client names a publisher's User-Agent: "OBS Studio 31.0", "Chrome 131".
function client(ua) {
  if (!ua) return '';
  const m = ua.match(/OBS[- ]?Studio\/?\s*([\d.]+)?/i)
    || ua.match(/(Edg|OPR|Firefox|Chrome|HeadlessChrome)\/(\d+)/)
    || ua.match(/Version\/(\d+)[\d.]* (?:Mobile\/\S+ )?Safari/);
  if (!m) return ua.length > 48 ? ua.slice(0, 48) + '…' : ua;
  if (/OBS/i.test(m[0])) return 'OBS Studio' + (m[1] ? ' ' + m[1] : '');
  if (m.length === 2) return 'Safari ' + m[1];
  const names = { Edg: 'Edge', OPR: 'Opera', HeadlessChrome: 'Chrome' };
  return (names[m[1]] || m[1]) + ' ' + m[2];
}

function badge(text, dot) {
  $('badge-text').textContent = text;
  $('badge-dot').className = 'size-1.5 rounded-full ' + dot;
}

// ---------------------------------------------------------------- stream

if (page === 'stream') {
  let last = null; // previous {bytes, at}
  let wasLive = false;

  async function poll() {
    let info = null;
    try {
      const r = await fetch('/api/stream/' + STREAM.split('/').map(encodeURIComponent).join('/'), { cache: 'no-store' });
      if (r.ok) info = await r.json();
    } catch { /* server restarting */ }

    if (!info) {
      $('card').dataset.state = 'waiting';
      badge(wasLive ? 'ENDED' : 'WAITING', wasLive ? 'bg-slate-400' : 'bg-amber-400');
      $('subtitle').textContent = wasLive ? 'The publisher left. Waiting for the next one.' : 'Waiting for a publisher on /whip/' + STREAM;
      for (const id of ['video', 'audio', 'rate', 'viewers']) $(id).textContent = '—';
      $('uptime').textContent = '';
      last = null;
      return;
    }
    const listed = [...document.querySelectorAll('nav a')].some((a) => a.getAttribute('href') === '/stream/' + STREAM);
    if (!wasLive && !listed) {
      // First time live: refresh the sidebar.
      wasLive = true;
      location.reload();
      return;
    }
    wasLive = true;
    $('card').dataset.state = 'live';
    badge('LIVE', 'bg-emerald-500');
    $('subtitle').textContent = 'from ' + (client(info.user_agent) || info.publisher);
    $('video').textContent = info.video || 'none';
    $('audio').textContent = info.audio || 'none';
    $('viewers').textContent = info.viewers;
    const now = performance.now();
    if (last && now > last.at) $('rate').textContent = fmtRate((info.bytes - last.bytes) * 8000 / (now - last.at));
    last = { bytes: info.bytes, at: now };
    $('publisher').textContent = 'Publisher ' + info.publisher;
    $('uptime').textContent = 'live for ' + fmtUptime(Date.now() - Date.parse(info.started));
  }
  poll();
  setInterval(poll, 2000);
}

// --------------------------------------------------------------- publish

if (page === 'publish') {
  const stage = $('stage'), video = $('video'), btn = $('btn-live'), logEl = $('log');
  const tokenEl = $('token');
  let media = null, pc = null, location_ = null, statsTimer = 0, lastBytes = null;

  const log = (msg) => {
    const t = new Date().toLocaleTimeString();
    logEl.textContent += t + '  ' + msg + '\n';
    logEl.scrollTop = logEl.scrollHeight;
  };
  const setState = (s) => { stage.dataset.state = s; };
  const fail = (title, err) => {
    setState('error');
    badge('ERROR', 'bg-red-500');
    $('error-title').textContent = title;
    $('error-text').textContent = String(err && err.message || err || '');
    log(title + ': ' + ($('error-text').textContent));
  };

  if (tokenEl) {
    try { tokenEl.value = localStorage.getItem('whip-token') || ''; } catch { }
    tokenEl.addEventListener('change', () => { try { localStorage.setItem('whip-token', tokenEl.value); } catch { } });
  }

  async function listDevices() {
    const devices = await navigator.mediaDevices.enumerateDevices();
    for (const [sel, kind] of [[$('cam'), 'videoinput'], [$('mic'), 'audioinput']]) {
      const cur = sel.value;
      sel.replaceChildren();
      if (kind === 'audioinput') sel.append(new Option('No audio', 'none'));
      devices.filter((d) => d.kind === kind).forEach((d, i) => sel.append(new Option(d.label || kind + ' ' + (i + 1), d.deviceId)));
      if ([...sel.options].some((o) => o.value === cur)) sel.value = cur;
      else if (kind === 'audioinput' && sel.options.length > 1) sel.selectedIndex = 1;
    }
  }

  async function openMedia() {
    if (media) media.getTracks().forEach((t) => t.stop());
    const cam = $('cam').value, mic = $('mic').value;
    try {
      media = await navigator.mediaDevices.getUserMedia({
        video: { deviceId: cam ? { exact: cam } : undefined, width: { ideal: 1280 }, height: { ideal: 720 }, frameRate: { ideal: 30 } },
        audio: mic === 'none' ? false : { deviceId: mic ? { exact: mic } : undefined },
      });
    } catch (err) {
      fail("Can't open the camera", err);
      return false;
    }
    video.srcObject = media;
    const s = media.getVideoTracks()[0]?.getSettings() || {};
    if (s.width) { $('res').textContent = s.width + '×' + s.height; $('res').classList.remove('hidden'); }
    if (!pc) { setState('preview'); badge('PREVIEW', 'bg-slate-400'); }
    return true;
  }

  function preferH264(tr) {
    if (!RTCRtpSender.getCapabilities || !tr.setCodecPreferences) return;
    const codecs = RTCRtpSender.getCapabilities('video').codecs;
    const h264 = codecs.filter((c) => c.mimeType.toLowerCase() === 'video/h264' && /packetization-mode=1/.test(c.sdpFmtpLine || ''));
    if (h264.length) tr.setCodecPreferences(h264);
  }

  function waitGathering(pc) {
    if (pc.iceGatheringState === 'complete') return Promise.resolve();
    return new Promise((resolve) => {
      const done = () => { if (pc.iceGatheringState === 'complete') resolve(); };
      pc.addEventListener('icegatheringstatechange', done);
      setTimeout(resolve, 2000); // enough for host and STUN candidates
    });
  }

  async function goLive() {
    if (!media) return;
    btn.disabled = true;
    setState('connecting');
    badge('CONNECTING', 'bg-amber-400');
    $('ice').textContent = 'connecting';
    try {
      pc = new RTCPeerConnection({ iceServers: window.ICE_SERVERS || [] });
      pc.addEventListener('connectionstatechange', () => {
        log('connection ' + pc.connectionState);
        $('ice').textContent = pc.connectionState;
        if (pc.connectionState === 'connected') {
          setState('live');
          badge('LIVE', 'bg-red-500');
          $('watch').classList.remove('hidden');
          setTimeout(addToSidebar, 1500); // once the first key frame is in
        } else if (pc.connectionState === 'failed') {
          stop(false);
          fail('Connection failed', 'no UDP path to the server; see doc/guide.md, Network');
        }
      });
      for (const t of media.getTracks()) {
        const tr = pc.addTransceiver(t, { direction: 'sendonly', streams: [media] });
        if (t.kind === 'video') {
          preferH264(tr);
          const p = tr.sender.getParameters();
          p.encodings = p.encodings && p.encodings.length ? p.encodings : [{}];
          p.encodings[0].maxBitrate = 2500000;
          tr.sender.setParameters(p).catch(() => { });
        }
      }
      await pc.setLocalDescription(await pc.createOffer());
      await waitGathering(pc);
      log('POST ' + WHIP_URL);
      const headers = { 'Content-Type': 'application/sdp' };
      if (tokenEl && tokenEl.value) headers.Authorization = 'Bearer ' + tokenEl.value;
      const res = await fetch(WHIP_URL, { method: 'POST', headers, body: pc.localDescription.sdp });
      const body = await res.text();
      if (res.status !== 201) throw new Error(res.status + ' ' + body.trim());
      location_ = res.headers.get('Location');
      log('201 Created, session ' + location_);
      await pc.setRemoteDescription({ type: 'answer', sdp: body });
      const m = body.match(/a=rtpmap:\d+ (H264|VP8|VP9|AV1)\/90000/i);
      if (m) { $('codec').textContent = m[1].toUpperCase(); $('codec').classList.remove('hidden'); }
      statsTimer = setInterval(stats, 1000);
      btn.textContent = 'Stop';
      btn.disabled = false;
    } catch (err) {
      stop(false);
      fail("Can't publish", err);
      btn.disabled = false;
    }
  }

  // addToSidebar lists this stream under Live streams once it is live.
  async function addToSidebar() {
    let nav = document.querySelector('aside nav');
    const href = '/stream/' + STREAM;
    if (nav && [...nav.querySelectorAll('a')].some((a) => a.getAttribute('href') === href)) return;
    if (!nav) {
      nav = document.createElement('nav');
      nav.className = 'flex gap-1 overflow-x-auto pb-1 text-sm lg:flex-col lg:overflow-visible';
      document.querySelector('aside p.border-dashed')?.replaceWith(nav);
    }
    const a = document.createElement('a');
    a.href = href;
    a.className = 'flex shrink-0 items-center gap-2.5 rounded-lg px-3 py-2 transition bg-white font-medium text-slate-900 shadow-sm ring-1 ring-slate-200';
    const dot = document.createElement('span');
    dot.className = 'size-2 shrink-0 rounded-full bg-emerald-500';
    const name = document.createElement('span');
    name.className = 'truncate';
    name.textContent = STREAM;
    a.append(dot, name);
    nav.append(a);
  }

  async function stats() {
    if (!pc) return;
    const report = await pc.getStats();
    report.forEach((s) => {
      if (s.type === 'outbound-rtp' && s.kind === 'video') {
        const now = s.timestamp;
        if (lastBytes) {
          $('rate').textContent = fmtRate((s.bytesSent - lastBytes.bytes) * 8000 / (now - lastBytes.at));
          $('rate').classList.remove('hidden');
        }
        lastBytes = { bytes: s.bytesSent, at: now };
        if (s.frameWidth) $('res').textContent = s.frameWidth + '×' + s.frameHeight;
      }
    });
  }

  function stop(sendDelete = true) {
    clearInterval(statsTimer);
    lastBytes = null;
    if (sendDelete && location_) {
      const headers = {};
      if (tokenEl && tokenEl.value) headers.Authorization = 'Bearer ' + tokenEl.value;
      fetch(location_, { method: 'DELETE', headers, keepalive: true }).then((r) => log('DELETE ' + r.status)).catch(() => { });
    }
    location_ = null;
    if (pc) { pc.close(); pc = null; }
    btn.textContent = 'Go live';
    $('ice').textContent = 'offline';
    $('rate').classList.add('hidden');
    $('codec').classList.add('hidden');
    $('watch').classList.add('hidden');
    if (media) { setState('preview'); badge('PREVIEW', 'bg-slate-400'); }
  }

  btn.addEventListener('click', () => (pc ? stop() : goLive()));
  $('cam').addEventListener('change', async () => { await openMedia(); replaceTracks(); });
  $('mic').addEventListener('change', async () => { await openMedia(); replaceTracks(); });
  function replaceTracks() {
    if (!pc || !media) return;
    for (const tr of pc.getTransceivers()) {
      const kind = tr.sender.track?.kind || tr.receiver.track?.kind;
      const t = media.getTracks().find((x) => x.kind === kind);
      if (t) tr.sender.replaceTrack(t);
    }
  }
  addEventListener('pagehide', () => { if (pc) stop(); });

  (async () => {
    if (!navigator.mediaDevices?.getUserMedia) {
      fail('No camera access', 'the page must be opened over https:// or on localhost');
      return;
    }
    if (await openMedia()) await listDevices();
    log('camera ready');
  })();
}
