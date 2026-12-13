(function () {
  if (window.__cvAdminLoaded) return;
  window.__cvAdminLoaded = true;

  if (!document.getElementById('cv-admin-css')) {
    var link = document.createElement('link');
    link.id = 'cv-admin-css';
    link.rel = 'stylesheet';
    link.href = '/ctrl/static/admin-inject.css?v=16';
    document.head.appendChild(link);
  }

  // Pause Homepage background Docker stats/statuses SWR fetches when tab is hidden
  var dockerFetchMem = Object.create(null);
  window.__cvClearDockerCache = function () {
    dockerFetchMem = Object.create(null);
  };
  if (typeof window.fetch === 'function') {
    var origFetch = window.fetch.bind(window);
    window.fetch = function (input, init) {
      var method = ((init && init.method) || (input && input.method) || 'GET').toUpperCase();
      var rawUrl = typeof input === 'string' ? input : (input && input.url) || '';
      if (method === 'GET' && rawUrl) {
        var pathUrl = rawUrl;
        try {
          if (/^https?:\/\//i.test(rawUrl)) {
            var parsed = new URL(rawUrl, window.location.origin);
            if (parsed.origin === window.location.origin) pathUrl = parsed.pathname + parsed.search;
            else pathUrl = '';
          }
        } catch (_) { pathUrl = ''; }
        if (pathUrl.indexOf('/api/docker/stats') === 0 || pathUrl.indexOf('/api/docker/statuses') === 0) {
          if (document.visibilityState === 'hidden' && Object.prototype.hasOwnProperty.call(dockerFetchMem, pathUrl)) {
            return Promise.resolve(new Response(dockerFetchMem[pathUrl], {
              status: 200,
              headers: { 'Content-Type': 'application/json' }
            }));
          }
          return origFetch(input, init).then(function (resp) {
            if (resp && resp.ok) {
              try {
                resp.clone().text().then(function (txt) {
                  dockerFetchMem[pathUrl] = txt;
                }).catch(function () {});
              } catch (_) {}
            }
            return resp;
          });
        }
      }
      return origFetch(input, init);
    };
  }

  // ===== 1. HOST-AWARE DUAL URL MAP =====
  var HOST = window.location.hostname;
  var IS_LOCAL = /^(192\.168\.|10\.|100\.|127\.|localhost$)/i.test(HOST);
  var ADMIN_LOCAL_URL = 'http://192.168.1.100:3006';
  var ADMIN_REMOTE_URL = 'https://admin.homelab.example.com';
  var PUBLIC_REMOTE_URL = 'https://home.homelab.example.com';

  var BUILTIN_DUAL_URLS = [
    { local: 'http://192.168.1.100:8097', remote: 'https://jellyfin.homelab.example.com' },
    { local: 'http://192.168.1.100:5055', remote: 'https://jellyseerr.homelab.example.com' },
    { local: 'http://192.168.1.100:5000', remote: 'https://kavita.homelab.example.com' },
    { local: 'http://192.168.1.100:25600', remote: 'https://komga.homelab.example.com' },
    { local: 'http://192.168.1.100:2283', remote: 'https://immich.homelab.example.com' },
    { local: 'http://192.168.1.100:2342', remote: 'https://photoprism.homelab.example.com' },
    { local: 'http://192.168.1.100:9988', remote: 'https://searxng.homelab.example.com' },
    { local: 'http://192.168.1.100:5005', remote: 'https://webdav.homelab.example.com' },
    { local: 'http://192.168.1.100:32771', remote: 'https://pdfutils.homelab.example.com' },
    { local: 'http://192.168.1.100:32773', remote: 'https://speedtest.homelab.example.com' },
    { local: 'https://192.168.1.100:3001', remote: 'https://browser.homelab.example.com' },
    { local: 'https://192.168.1.10:8006', remote: 'https://proxmox.homelab.example.com' }
  ];
  var DUAL_URL_MAP = BUILTIN_DUAL_URLS.slice();

  function replaceDualUrlMap(list) {
    if (!Array.isArray(list)) return;
    var next = [];
    var seen = Object.create(null);
    list.forEach(function (pair) {
      if (!pair || !pair.local || !pair.remote) return;
      var k = normUrl(pair.local);
      if (!k || seen[k]) return;
      seen[k] = true;
      next.push({ local: pair.local, remote: pair.remote });
    });
    DUAL_URL_MAP = next;
    rewriteLinksAndStats();
  }

  var ON_DEMAND_META = {
    'speedtest-librespeed-1-speedtest-librespeed-1-1': { label: 'LibreSpeed', local: 'http://192.168.1.100:32773', remote: 'https://speedtest.homelab.example.com' },
    'big-bear-stirling-pdf': { label: 'Stirling PDF', local: 'http://192.168.1.100:32771', remote: 'https://pdfutils.homelab.example.com' },
    'f1-remote-chrome': { label: 'Remote Chrome', local: 'https://192.168.1.100:3001', remote: 'https://browser.homelab.example.com' },
    'convertx': { label: 'ConvertX', local: 'http://192.168.1.100:3333', remote: '' },
    'big-bear-it-tools': { label: 'IT-Tools', local: 'http://192.168.1.100:32770', remote: '' },
    'nextcloud': { label: 'Nextcloud', local: 'http://192.168.1.100:10081', remote: '' }
  };

  var FONT_STACKS = {
    inter:   "'Inter Tight', system-ui, -apple-system, sans-serif",
    space:   "'Space Grotesk', system-ui, sans-serif",
    jakarta: "'Plus Jakarta Sans', system-ui, sans-serif",
    outfit:  "'Outfit', system-ui, sans-serif",
    mono:    "'JetBrains Mono', ui-monospace, monospace",
    system:  "system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif"
  };

  var FONT_URLS = {
    inter:   'https://fonts.googleapis.com/css2?family=Inter+Tight:wght@300;400;500;600;700&display=swap',
    space:   'https://fonts.googleapis.com/css2?family=Space+Grotesk:wght@400;500;600;700&display=swap',
    jakarta: 'https://fonts.googleapis.com/css2?family=Plus+Jakarta+Sans:wght@400;500;600;700&display=swap',
    outfit:  'https://fonts.googleapis.com/css2?family=Outfit:wght@300;400;500;600;700&display=swap',
    mono:    'https://fonts.googleapis.com/css2?family=JetBrains+Mono:wght@400;500;600&display=swap'
  };
  var loadedFonts = Object.create(null);
  function ensureFontLoaded(fontKey) {
    var url = FONT_URLS[fontKey];
    if (!url || loadedFonts[fontKey]) return;
    loadedFonts[fontKey] = true;
    if (!document.getElementById('cv-font-preconnect')) {
      var pc1 = document.createElement('link');
      pc1.id = 'cv-font-preconnect';
      pc1.rel = 'preconnect';
      pc1.href = 'https://fonts.googleapis.com';
      document.head.appendChild(pc1);
      var pc2 = document.createElement('link');
      pc2.rel = 'preconnect';
      pc2.href = 'https://fonts.gstatic.com';
      pc2.crossOrigin = 'anonymous';
      document.head.appendChild(pc2);
    }
    var l = document.createElement('link');
    l.id = 'cv-font-' + fontKey;
    l.rel = 'stylesheet';
    l.href = url;
    document.head.appendChild(l);
  }

  function normUrl(u) { return (u || '').replace(/\/+$/, '').toLowerCase(); }

  var syncRafScheduled = false;
  function scheduleDomSync() {
    if (syncRafScheduled) return;
    syncRafScheduled = true;
    requestAnimationFrame(function () {
      syncRafScheduled = false;
      tagServicesHost();
      rewriteLinksAndStats();
    });
  }

  function rewriteLinksAndStats() {
    document.querySelectorAll('a[href]').forEach(function (a) {
      if (a.closest('#cv-topbar-wrap') || a.closest('#cv-specs-pane') || a.closest('#cv-drawer') || a.closest('#cv-ctx-menu') || a.closest('#cv-preset-modal-backdrop')) return;
      var orig = a.getAttribute('data-cv-orig-href') || a.getAttribute('href') || '';
      if (!a.getAttribute('data-cv-orig-href')) a.setAttribute('data-cv-orig-href', orig);
      var n = normUrl(orig);
      var matched = null;
      for (var i = 0; i < DUAL_URL_MAP.length; i++) {
        var entry = DUAL_URL_MAP[i];
        if (n === normUrl(entry.local) || n === normUrl(entry.remote)) { matched = entry; break; }
      }
      var card = a.closest('.service-card');
      var isIconLink = a.classList.contains('service-icon');
      if (isIconLink) {
        a.querySelectorAll('.cv-lan-badge').forEach(function (x) { x.remove(); });
      }
      if (matched) {
        var target = IS_LOCAL ? matched.local : matched.remote;
        if (a.getAttribute('href') !== target) a.setAttribute('href', target);
        a.querySelectorAll('.cv-lan-badge').forEach(function (x) { x.remove(); });
        if (card) card.querySelectorAll('.cv-lan-badge').forEach(function (x) { x.remove(); });
      } else if (!IS_LOCAL && !isIconLink && /^https?:\/\/(192\.168\.|10\.|172\.(1[6-9]|2\d|3[01])\.)/i.test(orig)) {
        var nameEl = a.querySelector('.service-name');
        if (nameEl && !(card && card.querySelector('.cv-lan-badge')) && !nameEl.querySelector('.cv-lan-badge')) {
          var b = document.createElement('span');
          b.className = 'cv-lan-badge';
          b.textContent = 'LAN';
          b.title = 'Local LAN / Tailscale only (' + orig + ')';
          var descEl = nameEl.querySelector('.service-description');
          if (descEl) nameEl.insertBefore(b, descEl);
          else nameEl.appendChild(b);
        }
      }
    });

    document.querySelectorAll('.service-card').forEach(function (card) {
      var stats = card.querySelector('.service-stats');
      if (!stats) return;
      var ds = card.querySelector('.docker-status');
      if (!ds) return;
      var isUp = ds.classList.contains('docker-status-running') ||
        ds.classList.contains('docker-status-healthy') ||
        ds.classList.contains('docker-status-partial');
      var shouldHide = !isUp;
      if (stats.classList.contains('cv-hide-stats') !== shouldHide) {
        stats.classList.toggle('cv-hide-stats', shouldHide);
      }
    });
  }

  // ===== 2. COLOR CONVERSIONS & ADAPTIVE PALETTE ANALYZER =====
  function hexToRgb(hex) {
    var h = (hex || '#000000').replace('#', '').trim();
    if (h.length === 3) h = h[0] + h[0] + h[1] + h[1] + h[2] + h[2];
    var num = parseInt(h, 16);
    if (isNaN(num)) return [16, 20, 38];
    return [(num >> 16) & 255, (num >> 8) & 255, num & 255];
  }
  function rgbToHex(r, g, b) {
    return '#' + [r, g, b].map(function (v) {
      var s = Math.max(0, Math.min(255, Math.round(v))).toString(16);
      return s.length < 2 ? '0' + s : s;
    }).join('');
  }
  function rgbStrToHex(str, fallbackHex) {
    var parts = String(str || '').split(',').map(function (x) { return parseInt(x.trim(), 10); });
    if (parts.length === 3 && parts.every(function (n) { return !isNaN(n); })) {
      return rgbToHex(parts[0], parts[1], parts[2]);
    }
    return fallbackHex || '#0e1222';
  }
  function hexToRgbStr(hex) {
    var rgb = hexToRgb(hex);
    return rgb[0] + ', ' + rgb[1] + ', ' + rgb[2];
  }
  function rgbToHsl(r, g, b) {
    r /= 255; g /= 255; b /= 255;
    var max = Math.max(r, g, b), min = Math.min(r, g, b);
    var h = 0, s = 0, l = (max + min) / 2;
    if (max !== min) {
      var d = max - min;
      s = l > 0.5 ? d / (2 - max - min) : d / (max + min);
      if (max === r) h = ((g - b) / d + (g < b ? 6 : 0)) / 6;
      else if (max === g) h = ((b - r) / d + 2) / 6;
      else h = ((r - g) / d + 4) / 6;
    }
    return [h * 360, s * 100, l * 100];
  }
  function hslToHex(h, s, l) {
    h = ((h % 360) + 360) % 360;
    s = Math.max(0, Math.min(100, s)) / 100;
    l = Math.max(0, Math.min(100, l)) / 100;
    var c = (1 - Math.abs(2 * l - 1)) * s;
    var x = c * (1 - Math.abs((h / 60) % 2 - 1));
    var m = l - c / 2;
    var r = 0, g = 0, b = 0;
    if (h < 60) { r = c; g = x; }
    else if (h < 120) { r = x; g = c; }
    else if (h < 180) { g = c; b = x; }
    else if (h < 240) { g = x; b = c; }
    else if (h < 300) { r = x; b = c; }
    else { r = c; b = x; }
    return rgbToHex((r + m) * 255, (g + m) * 255, (b + m) * 255);
  }
  function relLum(rgb) {
    var a = rgb.map(function (v) {
      v /= 255;
      return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
    });
    return 0.2126 * a[0] + 0.7152 * a[1] + 0.0722 * a[2];
  }

  function paletteFromSamples(avgRgb, vividRgb) {
    var isDark = relLum(avgRgb) < 0.40;
    var hsl = rgbToHsl(vividRgb[0], vividRgb[1], vividRgb[2]);
    var hue = hsl[1] < 10 ? 255 : hsl[0];
    var sat = Math.max(58, Math.min(86, hsl[1] < 12 ? 72 : hsl[1] + 14));
    var tintR = isDark ? Math.round(avgRgb[0] * 0.35 + 8) : Math.round(avgRgb[0] * 0.16 + 214);
    var tintG = isDark ? Math.round(avgRgb[1] * 0.35 + 10) : Math.round(avgRgb[1] * 0.16 + 214);
    var tintB = isDark ? Math.round(avgRgb[2] * 0.35 + 18) : Math.round(avgRgb[2] * 0.16 + 214);
    return {
      is_dark: isDark,
      accent: isDark ? hslToHex(hue, sat, 68) : hslToHex(hue, sat, 45),
      accent2: isDark ? hslToHex(hue + 52, sat, 62) : hslToHex(hue + 52, sat, 38),
      heading: isDark ? '#f5f7ff' : '#121322',
      text: isDark ? '#eceeff' : '#181a2b',
      muted: isDark ? '#b8bed9' : '#434763',
      glass_tint: tintR + ', ' + tintG + ', ' + tintB,
      glass_border: '255, 255, 255'
    };
  }

  var LIVE_PALETTES = {
    aurora_dark:  { avg: [20, 24, 52], vivid: [139, 108, 255] },
    aurora_light: { avg: [232, 224, 242], vivid: [110, 82, 240] },
    neon_mesh:    { avg: [14, 18, 38], vivid: [139, 108, 255] },
    starfield:    { avg: [10, 14, 30], vivid: [92, 160, 255] },
    ocean_dark:   { avg: [8, 28, 44], vivid: [32, 218, 200] },
    ocean_light:  { avg: [206, 238, 245], vivid: [14, 148, 178] },
    bokeh_dark:   { avg: [22, 14, 38], vivid: [244, 106, 178] },
    bokeh_light:  { avg: [245, 228, 238], vivid: [210, 62, 138] },
    sunset_dark:  { avg: [44, 18, 52], vivid: [255, 118, 92] },
    sunset_light: { avg: [252, 224, 214], vivid: [224, 86, 62] }
  };

  function computeAdaptivePalette(slot, modeHint) {
    return new Promise(function (resolve) {
      var isModeDark = modeHint === 'dark';
      if (slot.kind === 'color') {
        var c = hexToRgb(slot.color);
        return resolve(paletteFromSamples(c, c));
      }
      if (slot.kind === 'gradient') {
        var c1 = hexToRgb(slot.grad_c1), c2 = hexToRgb(slot.grad_c2), c3 = hexToRgb(slot.grad_c3);
        var avg = [(c1[0] + c2[0] + c3[0]) / 3, (c1[1] + c2[1] + c3[1]) / 3, (c1[2] + c2[2] + c3[2]) / 3];
        var best = c1, bestS = -1;
        [c1, c2, c3].forEach(function (rgb) {
          var s = rgbToHsl(rgb[0], rgb[1], rgb[2])[1];
          if (s > bestS) { bestS = s; best = rgb; }
        });
        return resolve(paletteFromSamples(avg, best));
      }
      if (slot.kind === 'live') {
        var pkey = slot.live_preset;
        if (LIVE_PALETTES[pkey + '_' + modeHint]) pkey = pkey + '_' + modeHint;
        var lp = LIVE_PALETTES[pkey] || (isModeDark ? LIVE_PALETTES.neon_mesh : LIVE_PALETTES.aurora_light);
        return resolve(paletteFromSamples(lp.avg, lp.vivid));
      }
      if (slot.kind === 'image' && slot.media_url) {
        var img = new Image();
        img.crossOrigin = 'anonymous';
        img.onload = function () {
          try {
            var cv = document.createElement('canvas'); cv.width = 40; cv.height = 40;
            var ctx = cv.getContext('2d'); ctx.drawImage(img, 0, 0, 40, 40);
            var data = ctx.getImageData(0, 0, 40, 40).data;
            var rSum = 0, gSum = 0, bSum = 0, cnt = 0, vBest = [139, 108, 255], vScore = -1;
            for (var i = 0; i < data.length; i += 4) {
              var r = data[i], g = data[i + 1], b = data[i + 2];
              rSum += r; gSum += g; bSum += b; cnt++;
              var hsl = rgbToHsl(r, g, b);
              var sc = hsl[1] * (1 - Math.abs(hsl[2] - 52) / 60);
              if (sc > vScore) { vScore = sc; vBest = [r, g, b]; }
            }
            var dimF = 1 - ((slot.bg_dim || 0) / 100);
            resolve(paletteFromSamples([rSum / cnt * dimF, gSum / cnt * dimF, bSum / cnt * dimF], vBest));
          } catch (_) {
            resolve(slot.palette || paletteFromSamples(isModeDark ? [18, 22, 42] : [235, 236, 245], [139, 108, 255]));
          }
        };
        img.onerror = function () {
          resolve(slot.palette || paletteFromSamples(isModeDark ? [18, 22, 42] : [235, 236, 245], [139, 108, 255]));
        };
        img.src = slot.media_url;
        return;
      }
      resolve(paletteFromSamples(isModeDark ? [14, 18, 34] : [232, 236, 246], [116, 130, 255]));
    });
  }

  // ===== 3. STROBE-FREE 24FPS CANVAS ENGINE (LOW-BANDWIDTH + ZERO LEAKS) =====
  var canvasAnimId = null;
  var canvasResizeHandler = null;
  var activeCanvasMode = null;

  function stopCanvasAnim() {
    if (canvasAnimId) { cancelAnimationFrame(canvasAnimId); canvasAnimId = null; }
    if (canvasResizeHandler) { window.removeEventListener('resize', canvasResizeHandler); canvasResizeHandler = null; }
  }

  function startCanvasPreset(canvas, preset, isDark, motion) {
    stopCanvasAnim();
    activeCanvasMode = { canvas: canvas, preset: preset, isDark: isDark, motion: motion || 'smooth' };
    var ctx = canvas.getContext('2d', { alpha: false });
    function resize() {
      canvas.width = Math.min(window.innerWidth, 960);
      canvas.height = Math.min(window.innerHeight, 600);
    }
    resize();
    canvasResizeHandler = resize;
    window.addEventListener('resize', canvasResizeHandler);

    var items = [];
    if (preset === 'starfield') {
      for (var i = 0; i < 95; i++) {
        items.push({ x: Math.random(), y: Math.random(), r: Math.random() * 1.5 + 0.5, sp: Math.random() * 0.00022 + 0.00005, ph: Math.random() * 6.28 });
      }
    } else if (preset === 'bokeh') {
      var cols = isDark
        ? ['rgba(139,108,255,0.22)', 'rgba(46,230,197,0.18)', 'rgba(255,92,168,0.18)', 'rgba(92,168,255,0.20)']
        : ['rgba(255,152,120,0.28)', 'rgba(162,138,255,0.26)', 'rgba(96,216,188,0.26)', 'rgba(122,188,255,0.26)'];
      for (var j = 0; j < 18; j++) {
        items.push({
          x: Math.random(), y: Math.random(), r: Math.random() * 90 + 44,
          vx: (Math.random() - 0.5) * 0.0004, vy: (Math.random() - 0.5) * 0.0004,
          c: cols[j % cols.length]
        });
      }
    }

    var speedMult = motion === 'calm' ? 0.45 : 1.0;
    var minInterval = motion === 'calm' ? 66 : 42; // 15-24 fps: silky smooth, zero backdrop cache thrash!
    var lastTs = 0;
    var t = 0;

    function drawFrame() {
      var w = canvas.width, h = canvas.height;
      if (preset === 'starfield') {
        var bg = ctx.createLinearGradient(0, 0, w, h);
        bg.addColorStop(0, '#050817'); bg.addColorStop(0.5, '#0c112b'); bg.addColorStop(1, '#140c29');
        ctx.fillStyle = bg; ctx.fillRect(0, 0, w, h);
        var g1 = ctx.createRadialGradient(w * (0.2 + Math.sin(t * 0.2) * 0.05), h * 0.25, 10, w * 0.2, h * 0.25, w * 0.48);
        g1.addColorStop(0, 'rgba(116,92,255,0.24)'); g1.addColorStop(1, 'transparent'); ctx.fillStyle = g1; ctx.fillRect(0, 0, w, h);
        var g2 = ctx.createRadialGradient(w * (0.8 + Math.cos(t * 0.16) * 0.05), h * 0.78, 10, w * 0.8, h * 0.78, w * 0.44);
        g2.addColorStop(0, 'rgba(42,218,200,0.18)'); g2.addColorStop(1, 'transparent'); ctx.fillStyle = g2; ctx.fillRect(0, 0, w, h);
        items.forEach(function (s) {
          s.y -= s.sp * speedMult;
          if (s.y < 0) { s.y = 1; s.x = Math.random(); }
          var alpha = 0.58 + 0.36 * Math.sin(t * 0.7 + s.ph);
          ctx.fillStyle = 'rgba(235,240,255,' + alpha.toFixed(2) + ')';
          ctx.beginPath(); ctx.arc(s.x * w, s.y * h, s.r, 0, Math.PI * 2); ctx.fill();
        });
      } else if (preset === 'ocean') {
        var obg = ctx.createLinearGradient(0, 0, 0, h);
        if (isDark) { obg.addColorStop(0, '#041224'); obg.addColorStop(1, '#08293f'); }
        else { obg.addColorStop(0, '#dff7ff'); obg.addColorStop(1, '#b6e6f5'); }
        ctx.fillStyle = obg; ctx.fillRect(0, 0, w, h);
        var layers = isDark
          ? ['rgba(46,230,197,0.15)', 'rgba(68,156,255,0.18)', 'rgba(126,102,255,0.16)']
          : ['rgba(18,176,166,0.18)', 'rgba(56,158,245,0.20)', 'rgba(116,120,255,0.15)'];
        layers.forEach(function (col, idx) {
          ctx.fillStyle = col; ctx.beginPath();
          var baseY = h * (0.42 + idx * 0.16); ctx.moveTo(0, h);
          for (var x = 0; x <= w; x += 24) {
            ctx.lineTo(x, baseY + Math.sin(x * 0.0055 + t * (0.55 + idx * 0.2) + idx * 2) * (24 + idx * 10));
          }
          ctx.lineTo(w, h); ctx.closePath(); ctx.fill();
        });
      } else if (preset === 'bokeh') {
        var bbg = ctx.createLinearGradient(0, 0, w, h);
        if (isDark) { bbg.addColorStop(0, '#0a0717'); bbg.addColorStop(1, '#180c2c'); }
        else { bbg.addColorStop(0, '#fdf0f6'); bbg.addColorStop(1, '#eaefff'); }
        ctx.fillStyle = bbg; ctx.fillRect(0, 0, w, h);
        items.forEach(function (o) {
          o.x += o.vx * speedMult; o.y += o.vy * speedMult;
          if (o.x < -0.1) o.x = 1.1; if (o.x > 1.1) o.x = -0.1;
          if (o.y < -0.1) o.y = 1.1; if (o.y > 1.1) o.y = -0.1;
          var rg = ctx.createRadialGradient(o.x * w, o.y * h, 2, o.x * w, o.y * h, o.r);
          rg.addColorStop(0, o.c); rg.addColorStop(1, 'transparent');
          ctx.fillStyle = rg; ctx.beginPath(); ctx.arc(o.x * w, o.y * h, o.r, 0, Math.PI * 2); ctx.fill();
        });
      }
    }

    drawFrame();
    if (motion === 'static') return;

    function tick(ts) {
      if (document.visibilityState !== 'visible') { canvasAnimId = null; return; }
      if (ts - lastTs >= minInterval) {
        lastTs = ts;
        t += 0.022 * speedMult;
        drawFrame();
      }
      canvasAnimId = requestAnimationFrame(tick);
    }
    canvasAnimId = requestAnimationFrame(tick);
  }

  // ===== 4. THEME + 4-SLOT APPEARANCE ENGINE =====
  var appearanceCfg = null;
  var uploadedWallpapers = [];
  var previewingPublic = false;

  function getTheme() { return localStorage.getItem('cv_admin_theme') || 'dark'; }

  function syncHtmlThemeClasses(themeBtnMode, effectiveIsDark) {
    var html = document.documentElement;
    var polarity = effectiveIsDark ? 'dark' : 'light';
    html.setAttribute('data-cv-theme', polarity);
    html.classList.remove(polarity === 'dark' ? 'light' : 'dark');
    html.classList.add(polarity);
    localStorage.setItem('theme-mode', polarity);
    var btn = document.getElementById('cv-theme-btn');
    if (btn) btn.textContent = themeBtnMode === 'dark' ? '☀ Light' : '☾ Dark';
  }

  function applySlotAppearance(slot, modeHint, updateBtnMode) {
    if (!slot) return;
    var pal = slot.palette || {};
    var isDark = (typeof pal.is_dark === 'boolean') ? pal.is_dark : (modeHint === 'dark');
    syncHtmlThemeClasses(updateBtnMode || modeHint, isDark);

    var html = document.documentElement;
    html.setAttribute('data-cv-motion', slot.motion || 'smooth');

    var root = html.style;
    var safeBlur = Math.min(24, Math.max(4, slot.glass_blur || 18));
    var safeSat = Math.min(160, Math.max(100, slot.glass_saturation || 135));
    var borderOp = Math.min(80, Math.max(6, slot.border_opacity || (isDark ? 18 : 50))) / 100;
    var cardRad = Math.min(24, Math.max(8, slot.card_radius || 16));

    root.setProperty('--cv-font', FONT_STACKS[slot.font_family] || FONT_STACKS.inter);
    ensureFontLoaded(slot.font_family || 'inter');
    root.setProperty('--cv-radius', cardRad + 'px');
    root.setProperty('--cv-accent', pal.accent || (isDark ? '#8b6cff' : '#6344f5'));
    root.setProperty('--cv-accent2', pal.accent2 || (isDark ? '#2ee6c5' : '#0a9d84'));
    root.setProperty('--cv-heading', pal.heading || (isDark ? '#f4f5ff' : '#141422'));
    root.setProperty('--cv-text', pal.text || (isDark ? '#eceeff' : '#181928'));
    root.setProperty('--cv-dim', pal.muted || (isDark ? '#b4b9d6' : '#4c4f69'));
    root.setProperty('--cv-glass-tint', pal.glass_tint || (isDark ? '14, 18, 34' : '255, 255, 255'));
    root.setProperty('--cv-glass-border', pal.glass_border || '255, 255, 255');
    root.setProperty('--cv-glass-alpha', ((slot.glass_opacity || 26) / 100).toFixed(2));
    root.setProperty('--cv-glass-alpha-hover', Math.min(0.65, ((slot.glass_opacity || 26) + 10) / 100).toFixed(2));
    root.setProperty('--cv-glass-blur', safeBlur + 'px');
    root.setProperty('--cv-glass-sat', safeSat + '%');
    root.setProperty('--cv-border-alpha', borderOp.toFixed(2));
    root.setProperty('--cv-border-hot-alpha', Math.min(0.92, borderOp + 0.28).toFixed(2));

    var wpRoot = document.getElementById('cv-wallpaper-root');
    if (!wpRoot) {
      wpRoot = document.createElement('div');
      wpRoot.id = 'cv-wallpaper-root';
      document.body.insertBefore(wpRoot, document.body.firstChild);
    }
    stopCanvasAnim();
    activeCanvasMode = null;
    wpRoot.innerHTML = '';
    wpRoot.style.background = isDark ? '#070914' : '#eef1f8';

    var blurCss = slot.bg_blur > 0 ? ('blur(' + Math.min(24, slot.bg_blur) + 'px)') : 'none';

    if (slot.kind === 'color') {
      wpRoot.style.background = slot.color || '#0a0f1f';
    } else if (slot.kind === 'gradient') {
      wpRoot.style.background = 'linear-gradient(' + (slot.grad_angle || 135) + 'deg, ' +
        (slot.grad_c1 || '#17103a') + ' 0%, ' +
        (slot.grad_c2 || '#0a1d36') + ' 50%, ' +
        (slot.grad_c3 || '#250d2b') + ' 100%)';
    } else if (slot.kind === 'image' && slot.media_url) {
      var img = document.createElement('img');
      img.id = 'cv-wp-media'; img.src = slot.media_url; img.alt = ''; img.style.filter = blurCss;
      wpRoot.appendChild(img);
    } else if (slot.kind === 'video' && slot.media_url) {
      var vid = document.createElement('video');
      vid.id = 'cv-wp-media'; vid.src = slot.media_url;
      vid.autoplay = true; vid.muted = true; vid.loop = true; vid.playsInline = true; vid.style.filter = blurCss;
      wpRoot.appendChild(vid);
    } else {
      var lp = slot.live_preset || (modeHint === 'dark' ? 'neon_mesh' : 'aurora');
      if (lp === 'starfield' || lp === 'ocean' || lp === 'bokeh') {
        var cv = document.createElement('canvas');
        cv.id = 'cv-wp-canvas';
        wpRoot.appendChild(cv);
        startCanvasPreset(cv, lp, modeHint === 'dark', slot.motion || 'smooth');
      } else {
        var div = document.createElement('div');
        div.id = 'cv-wp-live-css';
        var cls = 'cv-live-layer ';
        if (lp === 'aurora') cls += (modeHint === 'dark' ? 'cv-live-aurora-dark' : 'cv-live-aurora-light');
        else if (lp === 'sunset_silk') cls += (modeHint === 'dark' ? 'cv-live-sunset-dark' : 'cv-live-sunset-light');
        else cls += 'cv-live-neon-mesh';
        div.className = cls;
        wpRoot.appendChild(div);
      }
    }

    var scrim = document.createElement('div');
    scrim.id = 'cv-wp-scrim';
    var dimAmt = Math.max(0, Math.min(75, slot.bg_dim || 0)) / 100;
    scrim.style.background = isDark ? ('rgba(4,6,14,' + dimAmt + ')') : ('rgba(255,255,255,' + (dimAmt * 0.65) + ')');
    wpRoot.appendChild(scrim);
  }

  function applyActiveAppearance() {
    previewingPublic = false;
    var mode = getTheme();
    if (!appearanceCfg) {
      syncHtmlThemeClasses(mode, mode === 'dark');
      return;
    }
    var layout = appearanceCfg.admin_layout || 'top';
    if (layout !== 'top' && layout !== 'left' && layout !== 'right') layout = 'top';
    document.documentElement.setAttribute('data-cv-layout', layout);
    var slot = mode === 'dark' ? appearanceCfg.admin_dark : appearanceCfg.admin_light;
    applySlotAppearance(slot, mode, mode);
  }

  async function loadAppearance() {
    try {
      var res = await apiGet('/ctrl/api/appearance');
      appearanceCfg = res.config;
      uploadedWallpapers = res.uploads || [];
      applyActiveAppearance();
    } catch (_) {
      applyActiveAppearance();
    }
  }

  // ===== 5. TOAST & API HELPERS =====
  var toastTimer = null;
  function toast(msg, isErr) {
    var el = document.getElementById('cv-toast');
    if (!el) return;
    el.textContent = msg;
    el.className = 'show' + (isErr ? ' err' : '');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () { el.className = ''; }, 4200);
  }
  async function apiGet(path) {
    var res = await fetch(path, { credentials: 'same-origin' });
    if (res.status === 401) { window.location.href = '/ctrl/login'; throw new Error('Session expired'); }
    var data = await res.json().catch(function () { return {}; });
    if (!res.ok) throw new Error(data.error || ('HTTP ' + res.status));
    return data;
  }
  async function apiPost(path, body) {
    var res = await fetch(path, {
      method: 'POST', credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json', 'X-CasaVault-CSRF': '1' },
      body: JSON.stringify(body || {})
    });
    if (res.status === 401) { window.location.href = '/ctrl/login'; throw new Error('Session expired'); }
    var data = await res.json().catch(function () { return {}; });
    if (!res.ok) throw new Error(data.error || ('HTTP ' + res.status));
    return data;
  }

  // ===== 6. WEATHER =====
  var FALLBACK_LOC = { lat: 19.1136, lon: 72.8697, label: 'Mumbai, Andheri East' };
  var WMO_ICON = {
    0: '☀', 1: '🌤', 2: '⛅', 3: '☁', 45: '🌫', 48: '🌫',
    51: '🌦', 53: '🌦', 55: '🌧', 61: '🌧', 63: '🌧', 65: '🌧',
    71: '❄', 80: '🌦', 81: '🌧', 82: '⛈', 95: '⛈', 96: '⛈', 99: '⛈'
  };
  async function fetchWeatherFor(lat, lon, label) {
    var url = 'https://api.open-meteo.com/v1/forecast?latitude=' + encodeURIComponent(lat) +
      '&longitude=' + encodeURIComponent(lon) + '&current=temperature_2m,weather_code&timezone=auto';
    var res = await fetch(url); var d = await res.json(); var c = d.current || {};
    var payload = { at: Date.now(), label: label, temp: Math.round(c.temperature_2m), icon: WMO_ICON[c.weather_code] || '⛅' };
    localStorage.setItem('cv_weather_cache', JSON.stringify(payload));
    renderWeather(payload);
  }
  function renderWeather(p) {
    var el = document.getElementById('cv-weather');
    if (!el || !p) return;
    el.innerHTML = '<span>' + p.icon + ' ' + p.temp + '°C</span> <small>' + escapeHtml(p.label) + '</small>';
  }
  async function loadWeatherByIP() {
    try {
      var r = await fetch('https://ipwho.is/'); var j = await r.json();
      if (j && j.success && j.latitude && j.longitude) { await fetchWeatherFor(j.latitude, j.longitude, j.city || FALLBACK_LOC.label); return; }
    } catch (_) {}
    await fetchWeatherFor(FALLBACK_LOC.lat, FALLBACK_LOC.lon, FALLBACK_LOC.label);
  }
  async function loadWeather(forceGeo) {
    try {
      if (!forceGeo) {
        var cached = JSON.parse(localStorage.getItem('cv_weather_cache') || 'null');
        if (cached && (Date.now() - cached.at) < 15 * 60 * 1000) { renderWeather(cached); return; }
      }
      if (forceGeo && navigator.geolocation) {
        navigator.geolocation.getCurrentPosition(function (pos) {
          fetchWeatherFor(pos.coords.latitude.toFixed(4), pos.coords.longitude.toFixed(4), 'Your Location');
          toast('Weather updated using browser location');
        }, function () { loadWeatherByIP(); }, { timeout: 5000 });
        return;
      }
      await loadWeatherByIP();
    } catch (_) {
      try { await fetchWeatherFor(FALLBACK_LOC.lat, FALLBACK_LOC.lon, FALLBACK_LOC.label); } catch (__) {}
    }
  }

  // ===== 7. UNIFIED PAGE SHELL (ZERO REACT REPARENTING) =====
  function findServicesHost(container) {
    var lg = container.querySelector('#layout-groups');
    if (lg && lg.parentElement === container) return lg;
    var grp = container.querySelector('.services-group');
    if (grp) {
      var cur = grp;
      while (cur && cur.parentElement !== container) cur = cur.parentElement;
      if (cur && cur.parentElement === container) return cur;
    }
    var footer = container.querySelector('#footer');
    if (footer && footer.previousElementSibling && footer.previousElementSibling.id !== 'information-widgets') {
      return footer.previousElementSibling;
    }
    return null;
  }
  function tagServicesHost() {
    var container = document.querySelector('#inner_wrapper > .container');
    if (!container) return null;
    var host = findServicesHost(container);
    if (host && !host.classList.contains('cv-services-host')) host.classList.add('cv-services-host');
    return host;
  }

  function buildShell() {
    if (document.getElementById('cv-topbar-wrap')) return;
    var container = document.querySelector('#inner_wrapper > .container') || document.querySelector('#inner_wrapper') || document.body;
    var pubHref = IS_LOCAL ? ('http://' + HOST + ':3005') : PUBLIC_REMOTE_URL;
    var routeSwitchHref = IS_LOCAL ? ADMIN_REMOTE_URL : ADMIN_LOCAL_URL;
    var routeSwitchTitle = IS_LOCAL
      ? ('Switch to Remote HTTPS (' + ADMIN_REMOTE_URL + ')')
      : ('Switch to Direct LAN (' + ADMIN_LOCAL_URL + ')');

    var topWrap = document.createElement('div');
    topWrap.id = 'cv-topbar-wrap';
    topWrap.innerHTML =
      '<div class="cv-topbar cv-glass">' +
        '<div class="cv-brand-group">' +
          '<span class="cv-brand">CASAVAULT // ADMIN</span>' +
          '<a class="cv-route-pill cv-route-switch" id="cv-route-switch" href="' + routeSwitchHref + '" title="' + routeSwitchTitle + '">' + (IS_LOCAL ? 'DIRECT LAN 1G' : 'REMOTE HTTPS') + '</a>' +
        '</div>' +
        '<form class="cv-search-form" id="cv-search-form">' +
          '<input id="cv-search-input" type="search" placeholder="Search Google…" autocomplete="off" />' +
          '<button type="button" class="cv-engine-btn" id="cv-engine-btn" title="Switch search engine">Google</button>' +
        '</form>' +
        '<div class="cv-clock-weather">' +
          '<div class="cv-clock"><span class="cv-time" id="cv-time">--:--:--</span><span class="cv-date" id="cv-date">---</span></div>' +
          '<div class="cv-weather" id="cv-weather" title="Click to use exact browser location">⛅ --°C <small>Loading…</small></div>' +
        '</div>' +
        '<div class="cv-actions">' +
          '<a class="cv-btn" href="' + pubHref + '" title="Switch to Public Board">Public</a>' +
          '<button type="button" class="cv-btn" id="cv-theme-btn">' + (getTheme() === 'dark' ? '☀ Light' : '☾ Dark') + '</button>' +
          '<button type="button" class="cv-btn cv-btn-primary" id="cv-open-drawer">⚙ Controls</button>' +
          '<button type="button" class="cv-btn cv-btn-danger" id="cv-logout-btn" title="Sign out">Logout</button>' +
        '</div>' +
      '</div>';

    var specsPane = document.createElement('section');
    specsPane.id = 'cv-specs-pane';
    specsPane.innerHTML =
      '<div class="cv-telemetry" id="cv-telemetry">' +
        '<div class="cv-tcard cv-glass"><div class="cv-tcard-head"><span>CPU · POWER · TEMP</span><span id="cv-t-uptime">--</span></div><div class="cv-tcard-main" id="cv-t-cpu">Loading…</div><div class="cv-tcard-sub" id="cv-t-cpu-sub">--</div></div>' +
        '<div class="cv-tcard cv-glass"><div class="cv-tcard-head"><span>MEMORY · ZSWAP</span><span id="cv-t-ram-pct">--</span></div><div class="cv-tcard-main" id="cv-t-ram">Loading…</div><div class="cv-tcard-sub" id="cv-t-ram-sub">--</div></div>' +
        '<div class="cv-tcard cv-glass"><div class="cv-tcard-head"><span>LAN enp2s0 · WOL</span><span id="cv-t-net-spd">--</span></div><div class="cv-tcard-main" id="cv-t-net">Loading…</div><div class="cv-tcard-sub" id="cv-t-net-sub">--</div></div>' +
        '<div class="cv-tcard cv-glass"><div class="cv-tcard-head"><span>TAILSCALE · VPN</span><span id="cv-t-ts-cnt">--</span></div><div class="cv-tcard-main" id="cv-t-vpn">Loading…</div><div class="cv-tcard-sub" id="cv-t-ts-sub">--</div></div>' +
      '</div>' +
      '<div class="cv-drives-strip" id="cv-drives"></div>' +
      '<div class="cv-ondemand cv-glass" id="cv-ondemand"><span class="cv-ondemand-label">On-Demand</span><span style="color:var(--cv-dim);font-size:12px">Loading…</span></div>';

    container.insertBefore(topWrap, container.firstChild);
    container.insertBefore(specsPane, topWrap.nextSibling);
    tagServicesHost();

    var backdrop = document.createElement('div'); backdrop.id = 'cv-drawer-backdrop'; document.body.appendChild(backdrop);
    var drawer = document.createElement('aside'); drawer.id = 'cv-drawer';
    drawer.innerHTML =
      '<div class="cv-drawer-head"><div class="cv-drawer-title">CASAVAULT // CONTROLS</div><button type="button" class="cv-btn cv-btn-sm" id="cv-close-drawer">✕ Close</button></div>' +
      '<div class="cv-tabs" id="cv-tabs">' +
        '<button type="button" class="cv-tab active" data-tab="appearance">🎨 Appearance</button>' +
        '<button type="button" class="cv-tab" data-tab="services">➕ Services</button>' +
        '<button type="button" class="cv-tab" data-tab="public">🌐 Public</button>' +
        '<button type="button" class="cv-tab" data-tab="stacks">Stacks</button>' +
        '<button type="button" class="cv-tab" data-tab="containers">Containers</button>' +
        '<button type="button" class="cv-tab" data-tab="qbit">qBittorrent</button>' +
        '<button type="button" class="cv-tab" data-tab="seerr">Jellyseerr</button>' +
        '<button type="button" class="cv-tab" data-tab="apps">Apps & SSD</button>' +
        '<button type="button" class="cv-tab" data-tab="security">Security & 2FA</button>' +
      '</div>' +
      '<div class="cv-drawer-body" id="cv-drawer-body"></div>';
    document.body.appendChild(drawer);

    var ctxMenu = document.createElement('div'); ctxMenu.id = 'cv-ctx-menu'; ctxMenu.setAttribute('role', 'menu'); document.body.appendChild(ctxMenu);
    var pmBack = document.createElement('div'); pmBack.id = 'cv-preset-modal-backdrop';
    pmBack.innerHTML = '<div id="cv-preset-modal" role="dialog" aria-modal="true"></div>';
    document.body.appendChild(pmBack);
    pmBack.addEventListener('click', function (e) { if (e.target === pmBack) closePresetModal(); });

    var toastEl = document.createElement('div'); toastEl.id = 'cv-toast'; document.body.appendChild(toastEl);

    var engine = localStorage.getItem('cv_search_engine') || 'google';
    var engBtn = document.getElementById('cv-engine-btn');
    var searchIn = document.getElementById('cv-search-input');
    function syncEngine() {
      engBtn.textContent = engine === 'google' ? 'Google' : 'SearXNG';
      searchIn.placeholder = engine === 'google' ? 'Search Google…' : 'Search SearXNG…';
    }
    syncEngine();
    engBtn.addEventListener('click', function () {
      engine = engine === 'google' ? 'searxng' : 'google';
      localStorage.setItem('cv_search_engine', engine);
      syncEngine();
    });
    document.getElementById('cv-search-form').addEventListener('submit', function (e) {
      e.preventDefault();
      var q = searchIn.value.trim();
      if (!q) return;
      var base = engine === 'google'
        ? 'https://www.google.com/search?q='
        : (IS_LOCAL ? 'http://192.168.1.100:9988/search?q=' : 'https://searxng.homelab.example.com/search?q=');
      window.open(base + encodeURIComponent(q), '_blank', 'noopener');
      searchIn.value = '';
    });

    document.getElementById('cv-theme-btn').addEventListener('click', function () {
      var next = getTheme() === 'dark' ? 'light' : 'dark';
      localStorage.setItem('cv_admin_theme', next);
      applyActiveAppearance();
    });
    document.getElementById('cv-weather').addEventListener('click', function () { loadWeather(true); });
    document.getElementById('cv-logout-btn').addEventListener('click', async function () {
      await fetch('/ctrl/logout', { method: 'POST', credentials: 'same-origin' });
      window.location.href = '/ctrl/login';
    });

    function setDrawer(open) {
      drawer.classList.toggle('open', open);
      backdrop.classList.toggle('open', open);
      if (open) {
        editPanel = 'admin';
        editMode = getTheme();
        renderDrawerTab(currentTab);
      } else {
        stopDrawerPollers();
        if (previewingPublic) applyActiveAppearance();
      }
    }
    document.getElementById('cv-open-drawer').addEventListener('click', function () { setDrawer(true); });
    document.getElementById('cv-close-drawer').addEventListener('click', function () { setDrawer(false); });
    backdrop.addEventListener('click', function () { setDrawer(false); });

    document.getElementById('cv-tabs').addEventListener('click', function (e) {
      var btn = e.target.closest('.cv-tab');
      if (!btn) return;
      switchDrawerTab(btn.getAttribute('data-tab'));
    });
  }

  // ===== 8. CLOCK & IN-PLACE TELEMETRY (ZERO DOM TEARDOWN FLASH!) =====
  var clockTimer = null;
  function updateClock() {
    var now = new Date();
    var tEl = document.getElementById('cv-time'), dEl = document.getElementById('cv-date');
    if (tEl) tEl.textContent = now.toLocaleTimeString([], { hour12: false, hour: '2-digit', minute: '2-digit', second: '2-digit' });
    if (dEl) dEl.textContent = now.toLocaleDateString([], { weekday: 'short', day: '2-digit', month: 'short', year: 'numeric' });
  }
  function startClock() {
    updateClock();
    if (!clockTimer) {
      clockTimer = setInterval(function () {
        if (document.visibilityState === 'visible') updateClock();
      }, 1000);
    }
  }
  function stopClock() {
    if (clockTimer) { clearInterval(clockTimer); clockTimer = null; }
  }

  var telemetryTimer = null;
  function fmtUptime(sec) {
    var d = Math.floor(sec / 86400), h = Math.floor((sec % 86400) / 3600), m = Math.floor((sec % 3600) / 60);
    return (d > 0 ? d + 'd ' : '') + h + 'h ' + m + 'm';
  }
  function fmtSpeed(bps) {
    if (!bps || bps < 1024) return (bps || 0) + ' B/s';
    if (bps < 1048576) return (bps / 1024).toFixed(1) + ' KB/s';
    return (bps / 1048576).toFixed(2) + ' MB/s';
  }

  function patchDrivesInPlace(drivesEl, drives) {
    if (!drivesEl || !drives) return;
    if (drivesEl.children.length !== drives.length) {
      drivesEl.innerHTML = drives.map(function (_, idx) {
        return '<div class="cv-drive-pill cv-glass" data-didx="' + idx + '">' +
          '<div class="cv-drive-top"><span class="cv-drive-name"></span><span class="cv-drive-badges"><span class="cv-tag cv-d-state"></span><span class="cv-tag cv-d-temp"></span></span></div>' +
          '<div class="cv-drive-bar"><div class="cv-drive-fill"></div></div>' +
          '<div class="cv-drive-meta"><span class="cv-d-used"></span><span class="cv-d-free"></span></div>' +
        '</div>';
      }).join('');
    }
    drives.forEach(function (d, idx) {
      var card = drivesEl.children[idx];
      if (!card) return;
      var isStandby = d.state === 'STANDBY';
      var stateClass = isStandby ? 'cv-tag cv-d-state cv-tag-sleep' : 'cv-tag cv-d-state cv-tag-ok';
      var stateLabel = isStandby ? 'STANDBY' : (d.kind === 'hdd' ? 'RUNNING' : 'ACTIVE');

      var tempClass = 'cv-tag cv-d-temp cv-tag-temp';
      var tempLabel = 'Sleep';
      if (d.temp_c != null) {
        tempLabel = (d.temp_is_last ? '~' : '') + d.temp_c + '°C';
        if (!d.temp_is_last) {
          if (d.temp_c >= 58) tempClass = 'cv-tag cv-d-temp cv-tag-hot';
          else if (d.temp_c >= 50) tempClass = 'cv-tag cv-d-temp cv-tag-warn';
        }
      }

      var nameEl = card.querySelector('.cv-drive-name');
      if (nameEl.textContent !== d.name) { nameEl.textContent = d.name; nameEl.title = d.name; }
      var stEl = card.querySelector('.cv-d-state');
      if (stEl.textContent !== stateLabel) stEl.textContent = stateLabel;
      if (stEl.className !== stateClass) stEl.className = stateClass;
      var tpEl = card.querySelector('.cv-d-temp');
      if (tpEl.textContent !== tempLabel) tpEl.textContent = tempLabel;
      if (tpEl.className !== tempClass) tpEl.className = tempClass;
      tpEl.title = d.temp_is_last ? 'Last temp before standby (drive not woken)' : 'Live drive temperature';

      var fillEl = card.querySelector('.cv-drive-fill');
      var fillCls = d.used_pct >= 85 ? 'cv-drive-fill warn' : 'cv-drive-fill';
      if (fillEl.className !== fillCls) fillEl.className = fillCls;
      fillEl.style.width = Math.min(100, d.used_pct) + '%';

      var uTxt = d.used_gb.toFixed(0) + ' / ' + d.total_gb.toFixed(0) + ' GB (' + d.used_pct.toFixed(0) + '%)';
      var fTxt = d.free_gb.toFixed(0) + 'G free' + (d.load_cycles != null ? (' · LC ' + d.load_cycles) : '');
      var uEl = card.querySelector('.cv-d-used'), fEl = card.querySelector('.cv-d-free');
      if (uEl.textContent !== uTxt) uEl.textContent = uTxt;
      if (fEl.textContent !== fTxt) fEl.textContent = fTxt;
    });
  }

  async function pullTelemetry() {
    if (document.visibilityState !== 'visible') return;
    try {
      var s = await apiGet('/ctrl/api/telemetry');
      var upEl = document.getElementById('cv-t-uptime');
      if (upEl) upEl.textContent = 'up ' + fmtUptime(s.uptime_sec || 0);

      var cpuStr = s.cpu.percent.toFixed(1) + '%';
      if (s.cpu.power_avail) cpuStr += ' · ' + s.cpu.power_watts.toFixed(1) + 'W';
      if (s.cpu.temp_c > 0) cpuStr += ' · ' + s.cpu.temp_c.toFixed(0) + '°C';
      document.getElementById('cv-t-cpu').textContent = cpuStr;
      document.getElementById('cv-t-cpu-sub').textContent =
        'Load ' + s.cpu.load1.toFixed(2) + ' / ' + s.cpu.load5.toFixed(2) + ' / ' + s.cpu.load15.toFixed(2) +
        (s.cpu.nvme_temp_c > 0 ? (' · NVMe ' + s.cpu.nvme_temp_c.toFixed(0) + '°C') : '');

      var ramUsedG = (s.memory.used_mb / 1024).toFixed(1), ramTotG = (s.memory.total_mb / 1024).toFixed(1);
      document.getElementById('cv-t-ram-pct').textContent = s.memory.used_percent.toFixed(0) + '%';
      document.getElementById('cv-t-ram').textContent = ramUsedG + ' / ' + ramTotG + ' GiB';
      document.getElementById('cv-t-ram-sub').textContent =
        'zswap ' + s.memory.zswap_pool_mb.toFixed(0) + 'M (' + (s.memory.zswap_ratio > 0 ? s.memory.zswap_ratio.toFixed(1) + 'x' : 'idle') +
        ') · swap ' + s.memory.swap_used_mb.toFixed(0) + 'M';

      document.getElementById('cv-t-net-spd').textContent = (s.network.speed_mbps || 1000) + 'M · WoL:' + (s.network.wol || '?');
      document.getElementById('cv-t-net').textContent = '↓ ' + s.network.rx_mbps.toFixed(2) + ' · ↑ ' + s.network.tx_mbps.toFixed(2) + ' Mbps';
      document.getElementById('cv-t-net-sub').textContent = '192.168.1.100 (direct local gigabit)';

      var vpnTxt = s.vpn && s.vpn.running ? ('VPN ' + s.vpn.public_ip + (s.vpn.forwarded_port ? (':' + s.vpn.forwarded_port) : '')) : 'VPN Offline';
      document.getElementById('cv-t-vpn').textContent = vpnTxt;
      document.getElementById('cv-t-ts-cnt').textContent = (s.tailscale.online_peers || 0) + ' peers';
      var peersHtml = (s.tailscale.key_peers || []).map(function (p) { return (p.online ? '● ' : '○ ') + p.name; }).join('  ·  ');
      document.getElementById('cv-t-ts-sub').textContent = (s.tailscale.self_ip || '') + (peersHtml ? (' · ' + peersHtml) : '');

      patchDrivesInPlace(document.getElementById('cv-drives'), s.drives);
      rewriteLinksAndStats();
    } catch (_) {}
  }

  async function pullOnDemand() {
    if (document.visibilityState !== 'visible') return;
    try {
      var data = await apiGet('/ctrl/api/containers');
      window.__cvContainers = data.containers || [];
      renderOnDemandBar(window.__cvContainers);
    } catch (_) {}
  }

  function renderOnDemandBar(list) {
    var el = document.getElementById('cv-ondemand');
    if (!el) return;
    var byName = {};
    (list || []).forEach(function (c) { byName[c.name] = c; });
    var html = '<span class="cv-ondemand-label">On-Demand</span>';
    Object.keys(ON_DEMAND_META).forEach(function (name) {
      var m = ON_DEMAND_META[name], c = byName[name], up = c && c.state === 'running';
      var href = IS_LOCAL ? m.local : (m.remote || m.local);
      html += '<span class="cv-od-chip"><span class="cv-dot ' + (up ? 'up' : '') + '"></span>' +
        '<a href="' + href + '" target="_blank" rel="noopener">' + escapeHtml(m.label) + '</a>' +
        '<button type="button" class="cv-od-toggle ' + (up ? 'stop' : '') + '" data-od-name="' + escapeHtml(name) + '" data-od-act="' + (up ? 'stop' : 'start') + '">' +
        (up ? 'Stop' : 'Start') + '</button></span>';
    });
    el.innerHTML = html;
    el.querySelectorAll('.cv-od-toggle').forEach(function (btn) {
      btn.addEventListener('click', async function () {
        var cname = btn.getAttribute('data-od-name'), act = btn.getAttribute('data-od-act');
        btn.disabled = true; btn.textContent = '…';
        try {
          var res = await apiPost('/ctrl/api/containers/' + encodeURIComponent(cname) + '/' + act, {});
          if (window.__cvClearDockerCache) window.__cvClearDockerCache();
          toast(res.message || (cname + ' ' + act));
          await pullOnDemand();
        } catch (err) { toast(err.message, true); btn.disabled = false; }
      });
    });
  }

  function startPullLoop() {
    stopPullLoop();
    document.documentElement.classList.remove('cv-tab-hidden');
    if (document.visibilityState !== 'visible') {
      document.documentElement.classList.add('cv-tab-hidden');
      return;
    }
    startClock();
    pullTelemetry();
    pullOnDemand();
    if (activeCanvasMode && !canvasAnimId && activeCanvasMode.motion !== 'static') {
      startCanvasPreset(activeCanvasMode.canvas, activeCanvasMode.preset, activeCanvasMode.isDark, activeCanvasMode.motion);
    }
    var vid = document.querySelector('#cv-wallpaper-root video');
    if (vid) vid.play().catch(function () {});
    telemetryTimer = setInterval(function () { if (document.visibilityState === 'visible') pullTelemetry(); }, 10000);
  }
  function stopPullLoop() {
    document.documentElement.classList.add('cv-tab-hidden');
    stopClock();
    if (telemetryTimer) { clearInterval(telemetryTimer); telemetryTimer = null; }
    stopCanvasAnim();
    var vid = document.querySelector('#cv-wallpaper-root video');
    if (vid) vid.pause();
  }
  document.addEventListener('visibilitychange', function () {
    if (document.visibilityState === 'visible') startPullLoop();
    else stopPullLoop();
  });

  // ===== 9. FULL 4-SLOT APPEARANCE & THEMING STUDIO =====
  var currentTab = 'appearance';
  var editPanel = 'admin'; // admin | public
  var editMode = 'dark';   // dark | light

  var GRADIENT_PRESETS = [
    { name: 'Midnight Violet', c1: '#17103a', c2: '#0a1d36', c3: '#250d2b', angle: 135 },
    { name: 'Pastel Aurora',   c1: '#ffd6c2', c2: '#cfc4ff', c3: '#b3efe0', angle: 135 },
    { name: 'Emerald Abyss',   c1: '#061c21', c2: '#0b3838', c3: '#091829', angle: 140 },
    { name: 'Cyber Sunset',    c1: '#2d113f', c2: '#7a1f5c', c3: '#c85038', angle: 130 },
    { name: 'Rose Quartz',     c1: '#fce1ec', c2: '#dfe7ff', c3: '#e8fbf4', angle: 135 },
    { name: 'Arctic Mist',     c1: '#d9ecff', c2: '#e9e4ff', c3: '#d8f5ee', angle: 125 }
  ];

  var LIVE_OPTIONS = [
    { id: 'aurora',      name: 'Aurora Drift' },
    { id: 'neon_mesh',   name: 'Neon Mesh' },
    { id: 'starfield',   name: 'Starfield Nebula' },
    { id: 'ocean',       name: 'Ocean Waves' },
    { id: 'bokeh',       name: 'Glass Bokeh' },
    { id: 'sunset_silk', name: 'Sunset Silk' }
  ];

  async function renderAppearanceTab(body) {
    if (!appearanceCfg) await loadAppearance();
    var cfg = appearanceCfg;
    if (!cfg) { body.innerHTML = '<div style="color:var(--cv-red)">Unable to load appearance config.</div>'; return; }

    function currentSlotKey() { return editPanel + '_' + editMode; }

    function applyPreviewForSlot() {
      var slot = cfg[currentSlotKey()];
      if (editPanel === 'admin') {
        previewingPublic = false;
        localStorage.setItem('cv_admin_theme', editMode);
        applySlotAppearance(slot, editMode, editMode);
      } else {
        // Live-preview Public slot right on the viewport so you see exact wallpaper/colors/fonts before saving!
        previewingPublic = true;
        applySlotAppearance(slot, editMode, getTheme());
      }
    }

    function draw() {
      var slot = cfg[currentSlotKey()];
      var pal = slot.palette || {};
      var isAuto = slot.auto_theme !== false;
      var tintHex = rgbStrToHex(pal.glass_tint, pal.is_dark ? '#0e1222' : '#ffffff');
      var borderHex = rgbStrToHex(pal.glass_border, '#ffffff');

      var uploadsHtml = uploadedWallpapers.length
        ? uploadedWallpapers.map(function (u) {
            var active = slot.media_url === u.url;
            return '<div class="cv-list-row">' +
              '<div class="cv-row-meta"><div class="cv-row-title">' + escapeHtml(u.name) + ' (' + u.kind + ')</div>' +
              '<div class="cv-row-sub">' + (u.size / 1048576).toFixed(2) + ' MB</div></div>' +
              '<div class="cv-row-btns">' +
                '<button class="cv-btn cv-btn-sm ' + (active ? 'cv-btn-primary' : '') + '" data-use-up="' + escapeHtml(u.url) + '" data-up-kind="' + u.kind + '">Use</button>' +
                '<button class="cv-btn cv-btn-sm cv-btn-danger" data-del-up="' + escapeHtml(u.name) + '">✕</button>' +
              '</div></div>';
          }).join('')
        : '<div class="cv-row-sub" style="margin-bottom:8px">No uploaded wallpapers yet.</div>';

      body.innerHTML =
        '<div class="cv-section-h">1. Select Panel & Theme Mode (4 Independent Profiles)</div>' +
        '<div class="cv-grid-2" style="margin-bottom:6px">' +
          '<button class="cv-seg ' + (editPanel === 'admin' ? 'active' : '') + '" data-panel="admin">🛡 Admin Panel</button>' +
          '<button class="cv-seg ' + (editPanel === 'public' ? 'active' : '') + '" data-panel="public">🌐 Public Panel</button>' +
        '</div>' +
        '<div class="cv-grid-2" style="margin-bottom:10px">' +
          '<button class="cv-seg ' + (editMode === 'dark' ? 'active' : '') + '" data-mode="dark">☾ Dark Mode</button>' +
          '<button class="cv-seg ' + (editMode === 'light' ? 'active' : '') + '" data-mode="light">☀ Light Mode</button>' +
        '</div>' +

        '<div class="cv-slot-banner">' +
          '<span><strong>Editing:</strong> ' + (editPanel === 'admin' ? 'Admin Panel' : 'Public Panel') + ' · ' + (editMode === 'dark' ? 'Dark Mode' : 'Light Mode') + '</span>' +
          (editPanel === 'public' ? '<span style="opacity:0.85">👁 Live preview active</span>' : '<span style="opacity:0.85">Independent from Public</span>') +
        '</div>' +

        (editPanel === 'admin' ? (
          '<div class="cv-section-h">Landscape Specs & Stats Position (Admin)</div>' +
          '<div class="cv-grid-3" style="margin-bottom:6px">' +
            '<button class="cv-seg ' + (cfg.admin_layout === 'top' ? 'active' : '') + '" data-layout="top">⬆ Top</button>' +
            '<button class="cv-seg ' + (cfg.admin_layout === 'left' ? 'active' : '') + '" data-layout="left">⬅ Left</button>' +
            '<button class="cv-seg ' + (cfg.admin_layout === 'right' ? 'active' : '') + '" data-layout="right">➡ Right</button>' +
          '</div>' +
          '<div class="cv-row-sub" style="margin-bottom:12px">Portrait always stays cleanly unified on Top.</div>'
        ) : '') +

        '<div class="cv-section-h">2. Wallpaper (' + editPanel + ' · ' + editMode + ')</div>' +
        '<div class="cv-grid-3" style="margin-bottom:10px">' +
          '<button class="cv-seg ' + (slot.kind === 'live' ? 'active' : '') + '" data-kind="live">✨ Live</button>' +
          '<button class="cv-seg ' + (slot.kind === 'gradient' ? 'active' : '') + '" data-kind="gradient">🌈 Gradient</button>' +
          '<button class="cv-seg ' + (slot.kind === 'color' ? 'active' : '') + '" data-kind="color">🎨 Solid</button>' +
          '<button class="cv-seg ' + (slot.kind === 'image' ? 'active' : '') + '" data-kind="image">🖼 Image / GIF</button>' +
          '<button class="cv-seg ' + (slot.kind === 'video' ? 'active' : '') + '" data-kind="video">🎬 Live Video</button>' +
        '</div>' +

        (slot.kind === 'live' ? (
          '<div class="cv-grid-2" style="margin-bottom:8px">' +
            LIVE_OPTIONS.map(function (o) {
              return '<button class="cv-seg ' + (slot.live_preset === o.id ? 'active' : '') + '" data-live="' + o.id + '">' + o.name + '</button>';
            }).join('') +
          '</div>' +
          '<div class="cv-section-h">Live Wallpaper Motion</div>' +
          '<div class="cv-grid-3" style="margin-bottom:10px">' +
            '<button class="cv-seg ' + ((slot.motion || 'smooth') === 'smooth' ? 'active' : '') + '" data-motion="smooth">Smooth</button>' +
            '<button class="cv-seg ' + (slot.motion === 'calm' ? 'active' : '') + '" data-motion="calm">Calm</button>' +
            '<button class="cv-seg ' + (slot.motion === 'static' ? 'active' : '') + '" data-motion="static">Static</button>' +
          '</div>'
        ) : '') +

        (slot.kind === 'color' ? (
          '<div class="cv-color-row">' +
            '<label class="cv-color-pick">Background <input type="color" id="cv-ap-color" value="' + escapeHtml(slot.color) + '" /></label>' +
            '<input class="cv-input" id="cv-ap-color-hex" style="margin:0;max-width:120px" value="' + escapeHtml(slot.color) + '" />' +
          '</div>'
        ) : '') +

        (slot.kind === 'gradient' ? (
          '<div class="cv-swatch-row">' +
            GRADIENT_PRESETS.map(function (g, idx) {
              var bg = 'linear-gradient(' + g.angle + 'deg,' + g.c1 + ',' + g.c2 + ',' + g.c3 + ')';
              return '<button type="button" class="cv-swatch" data-gpreset="' + idx + '" style="background:' + bg + '">' + g.name + '</button>';
            }).join('') +
          '</div>' +
          '<div class="cv-color-row">' +
            '<label class="cv-color-pick">Stop 1 <input type="color" id="cv-gc1" value="' + escapeHtml(slot.grad_c1) + '" /></label>' +
            '<label class="cv-color-pick">Stop 2 <input type="color" id="cv-gc2" value="' + escapeHtml(slot.grad_c2) + '" /></label>' +
            '<label class="cv-color-pick">Stop 3 <input type="color" id="cv-gc3" value="' + escapeHtml(slot.grad_c3) + '" /></label>' +
          '</div>' +
          '<div class="cv-slider-row"><span>Angle</span><input type="range" id="cv-gangle" min="0" max="360" value="' + (slot.grad_angle || 135) + '" /><span>' + (slot.grad_angle || 135) + '°</span></div>'
        ) : '') +

        ((slot.kind === 'image' || slot.kind === 'video') ? (
          '<input class="cv-input" id="cv-media-url" placeholder="https://... or upload below" value="' + escapeHtml(slot.media_url || '') + '" />' +
          '<div style="display:flex;gap:8px;align-items:center;margin-bottom:10px;flex-wrap:wrap">' +
            '<label class="cv-btn">⬆ Upload File (max 25MB)<input type="file" id="cv-wp-file" accept="image/*,video/mp4,video/webm" style="display:none" /></label>' +
            '<button type="button" class="cv-btn" id="cv-apply-url">Preview URL</button>' +
          '</div>' +
          '<div class="cv-section-h">Server Uploads</div>' + uploadsHtml
        ) : '') +

        '<div class="cv-slider-row"><span>Wallpaper Dim</span><input type="range" id="cv-bg-dim" min="0" max="75" value="' + (slot.bg_dim || 0) + '" /><span>' + (slot.bg_dim || 0) + '%</span></div>' +
        ((slot.kind === 'image' || slot.kind === 'video') ? '<div class="cv-slider-row"><span>Wallpaper Blur</span><input type="range" id="cv-bg-bl" min="0" max="24" value="' + (slot.bg_blur || 0) + '" /><span>' + (slot.bg_blur || 0) + 'px</span></div>' : '') +

        '<div class="cv-section-h">3. Theming, Colors & Typography (' + editPanel + ' · ' + editMode + ')</div>' +
        '<div class="cv-grid-2" style="margin-bottom:8px">' +
          '<button class="cv-seg ' + (isAuto ? 'active' : '') + '" data-autotheme="true">✨ Auto from Wallpaper</button>' +
          '<button class="cv-seg ' + (!isAuto ? 'active' : '') + '" data-autotheme="false">🎛 Custom Colors</button>' +
        '</div>' +

        '<div class="cv-color-row">' +
          '<label class="cv-color-pick">Accent 1 <input type="color" id="cv-pal-acc1" value="' + escapeHtml(pal.accent || '#8b6cff') + '" /></label>' +
          '<label class="cv-color-pick">Accent 2 <input type="color" id="cv-pal-acc2" value="' + escapeHtml(pal.accent2 || '#2ee6c5') + '" /></label>' +
          '<label class="cv-color-pick">Headings <input type="color" id="cv-pal-head" value="' + escapeHtml(pal.heading || '#f4f5ff') + '" /></label>' +
          '<label class="cv-color-pick">Text <input type="color" id="cv-pal-text" value="' + escapeHtml(pal.text || '#eceeff') + '" /></label>' +
          '<label class="cv-color-pick">Muted <input type="color" id="cv-pal-muted" value="' + escapeHtml(pal.muted || '#b2b6d4') + '" /></label>' +
          '<label class="cv-color-pick">Glass Tint <input type="color" id="cv-pal-tint" value="' + escapeHtml(tintHex) + '" /></label>' +
          '<label class="cv-color-pick">Border <input type="color" id="cv-pal-bdr" value="' + escapeHtml(borderHex) + '" /></label>' +
        '</div>' +

        '<div class="cv-grid-2" style="margin-bottom:10px">' +
          '<button class="cv-seg ' + (pal.is_dark ? 'active' : '') + '" data-polarity="dark">Dark Glass Ink</button>' +
          '<button class="cv-seg ' + (!pal.is_dark ? 'active' : '') + '" data-polarity="light">Light Glass Ink</button>' +
        '</div>' +

        '<label style="font-size:11.5px;color:var(--cv-dim);display:block;margin-bottom:4px">Font Family</label>' +
        '<select class="cv-select" id="cv-font-sel">' +
          '<option value="inter"' + ((slot.font_family || 'inter') === 'inter' ? ' selected' : '') + '>Inter Tight (Clean Modern)</option>' +
          '<option value="space"' + (slot.font_family === 'space' ? ' selected' : '') + '>Space Grotesk (Tech Geometric)</option>' +
          '<option value="jakarta"' + (slot.font_family === 'jakarta' ? ' selected' : '') + '>Plus Jakarta Sans (Rounded)</option>' +
          '<option value="outfit"' + (slot.font_family === 'outfit' ? ' selected' : '') + '>Outfit (Minimal Display)</option>' +
          '<option value="mono"' + (slot.font_family === 'mono' ? ' selected' : '') + '>JetBrains Mono (Terminal)</option>' +
          '<option value="system"' + (slot.font_family === 'system' ? ' selected' : '') + '>System UI</option>' +
        '</select>' +

        '<div class="cv-slider-row"><span>Glass Opacity</span><input type="range" id="cv-gl-op" min="6" max="55" value="' + (slot.glass_opacity || 26) + '" /><span>' + (slot.glass_opacity || 26) + '%</span></div>' +
        '<div class="cv-slider-row"><span>Glass Blur (strobe-safe)</span><input type="range" id="cv-gl-bl" min="4" max="24" value="' + Math.min(24, slot.glass_blur || 18) + '" /><span>' + Math.min(24, slot.glass_blur || 18) + 'px</span></div>' +
        '<div class="cv-slider-row"><span>Glass Saturation</span><input type="range" id="cv-gl-sat" min="100" max="160" value="' + (slot.glass_saturation || 135) + '" /><span>' + (slot.glass_saturation || 135) + '%</span></div>' +
        '<div class="cv-slider-row"><span>Border Strength</span><input type="range" id="cv-gl-bop" min="6" max="80" value="' + (slot.border_opacity || (pal.is_dark ? 18 : 50)) + '" /><span>' + (slot.border_opacity || (pal.is_dark ? 18 : 50)) + '%</span></div>' +
        '<div class="cv-slider-row"><span>Card Corner Radius</span><input type="range" id="cv-gl-rad" min="8" max="24" value="' + (slot.card_radius || 16) + '" /><span>' + (slot.card_radius || 16) + 'px</span></div>' +

        '<div style="display:flex;gap:8px;flex-wrap:wrap;margin-top:12px">' +
          '<button type="button" class="cv-btn" id="cv-reauto">↺ Auto-Extract Colors</button>' +
          '<button type="button" class="cv-btn cv-btn-primary" id="cv-save-ap" style="flex:1">💾 Save All 4 Profiles</button>' +
        '</div>';

      async function onWallpaperChanged() {
        if (slot.auto_theme !== false) {
          slot.palette = await computeAdaptivePalette(slot, editMode);
        }
        applyPreviewForSlot();
      }

      body.querySelectorAll('[data-panel]').forEach(function (b) {
        b.addEventListener('click', function () {
          editPanel = b.getAttribute('data-panel');
          applyPreviewForSlot();
          draw();
        });
      });
      body.querySelectorAll('[data-mode]').forEach(function (b) {
        b.addEventListener('click', function () {
          editMode = b.getAttribute('data-mode');
          applyPreviewForSlot();
          draw();
        });
      });
      body.querySelectorAll('[data-layout]').forEach(function (b) {
        b.addEventListener('click', function () {
          cfg.admin_layout = b.getAttribute('data-layout');
          document.documentElement.setAttribute('data-cv-layout', cfg.admin_layout);
          draw();
        });
      });
      body.querySelectorAll('[data-kind]').forEach(function (b) {
        b.addEventListener('click', async function () { slot.kind = b.getAttribute('data-kind'); await onWallpaperChanged(); draw(); });
      });
      body.querySelectorAll('[data-live]').forEach(function (b) {
        b.addEventListener('click', async function () { slot.live_preset = b.getAttribute('data-live'); await onWallpaperChanged(); draw(); });
      });
      body.querySelectorAll('[data-motion]').forEach(function (b) {
        b.addEventListener('click', function () { slot.motion = b.getAttribute('data-motion'); applyPreviewForSlot(); draw(); });
      });
      body.querySelectorAll('[data-gpreset]').forEach(function (b) {
        b.addEventListener('click', async function () {
          var p = GRADIENT_PRESETS[Number(b.getAttribute('data-gpreset'))];
          slot.grad_c1 = p.c1; slot.grad_c2 = p.c2; slot.grad_c3 = p.c3; slot.grad_angle = p.angle;
          await onWallpaperChanged(); draw();
        });
      });
      body.querySelectorAll('[data-autotheme]').forEach(function (b) {
        b.addEventListener('click', async function () {
          slot.auto_theme = b.getAttribute('data-autotheme') === 'true';
          if (slot.auto_theme) slot.palette = await computeAdaptivePalette(slot, editMode);
          applyPreviewForSlot(); draw();
        });
      });
      body.querySelectorAll('[data-polarity]').forEach(function (b) {
        b.addEventListener('click', function () {
          slot.auto_theme = false;
          slot.palette.is_dark = b.getAttribute('data-polarity') === 'dark';
          applyPreviewForSlot(); draw();
        });
      });

      function bindColor(id, applyFn) {
        var el = document.getElementById(id);
        if (!el) return;
        el.addEventListener('input', function () {
          slot.auto_theme = false;
          applyFn(el.value);
          applyPreviewForSlot();
        });
      }
      bindColor('cv-pal-acc1', function (v) { slot.palette.accent = v; });
      bindColor('cv-pal-acc2', function (v) { slot.palette.accent2 = v; });
      bindColor('cv-pal-head', function (v) { slot.palette.heading = v; });
      bindColor('cv-pal-text', function (v) { slot.palette.text = v; });
      bindColor('cv-pal-muted', function (v) { slot.palette.muted = v; });
      bindColor('cv-pal-tint', function (v) { slot.palette.glass_tint = hexToRgbStr(v); });
      bindColor('cv-pal-bdr', function (v) { slot.palette.glass_border = hexToRgbStr(v); });

      var fontSel = document.getElementById('cv-font-sel');
      if (fontSel) fontSel.addEventListener('change', function () { slot.font_family = fontSel.value; applyPreviewForSlot(); });

      var colIn = document.getElementById('cv-ap-color'), colHex = document.getElementById('cv-ap-color-hex');
      if (colIn) colIn.addEventListener('input', async function () { slot.color = colIn.value; if (colHex) colHex.value = colIn.value; await onWallpaperChanged(); });
      if (colHex) colHex.addEventListener('change', async function () { slot.color = colHex.value; if (colIn) colIn.value = colHex.value; await onWallpaperChanged(); });
      ['cv-gc1', 'cv-gc2', 'cv-gc3'].forEach(function (id, idx) {
        var el = document.getElementById(id);
        if (el) el.addEventListener('input', async function () {
          if (idx === 0) slot.grad_c1 = el.value; if (idx === 1) slot.grad_c2 = el.value; if (idx === 2) slot.grad_c3 = el.value;
          await onWallpaperChanged();
        });
      });
      var ga = document.getElementById('cv-gangle');
      if (ga) ga.addEventListener('input', async function () { slot.grad_angle = Number(ga.value); ga.nextElementSibling.textContent = ga.value + '°'; await onWallpaperChanged(); });

      function bindRange(id, key, suffix, recompute) {
        var el = document.getElementById(id);
        if (!el) return;
        el.addEventListener('input', async function () {
          slot[key] = Number(el.value);
          el.nextElementSibling.textContent = el.value + suffix;
          if (recompute) await onWallpaperChanged();
          else applyPreviewForSlot();
        });
      }
      bindRange('cv-gl-op', 'glass_opacity', '%', false);
      bindRange('cv-gl-bl', 'glass_blur', 'px', false);
      bindRange('cv-gl-sat', 'glass_saturation', '%', false);
      bindRange('cv-gl-bop', 'border_opacity', '%', false);
      bindRange('cv-gl-rad', 'card_radius', 'px', false);
      bindRange('cv-bg-dim', 'bg_dim', '%', true);
      bindRange('cv-bg-bl', 'bg_blur', 'px', false);

      var apUrlBtn = document.getElementById('cv-apply-url');
      if (apUrlBtn) apUrlBtn.addEventListener('click', async function () {
        slot.media_url = (document.getElementById('cv-media-url').value || '').trim();
        await onWallpaperChanged(); draw(); toast('Wallpaper previewed');
      });
      var fileIn = document.getElementById('cv-wp-file');
      if (fileIn) fileIn.addEventListener('change', async function () {
        if (!fileIn.files || !fileIn.files[0]) return;
        var fd = new FormData(); fd.append('file', fileIn.files[0]); toast('Uploading wallpaper…');
        try {
          var res = await fetch('/ctrl/api/appearance/upload', { method: 'POST', credentials: 'same-origin', headers: { 'X-CasaVault-CSRF': '1' }, body: fd });
          var data = await res.json();
          if (!res.ok) throw new Error(data.error || ('HTTP ' + res.status));
          uploadedWallpapers.unshift(data.upload);
          slot.kind = data.upload.kind; slot.media_url = data.upload.url;
          await onWallpaperChanged(); draw(); toast('Uploaded! Click Save All 4 Profiles to persist.');
        } catch (err) { toast(err.message, true); }
      });
      body.querySelectorAll('[data-use-up]').forEach(function (b) {
        b.addEventListener('click', async function () { slot.media_url = b.getAttribute('data-use-up'); slot.kind = b.getAttribute('data-up-kind'); await onWallpaperChanged(); draw(); });
      });
      body.querySelectorAll('[data-del-up]').forEach(function (b) {
        b.addEventListener('click', async function () {
          var name = b.getAttribute('data-del-up');
          if (!confirm('Delete ' + name + '?')) return;
          try {
            await apiPost('/ctrl/api/appearance/uploads/' + encodeURIComponent(name), {});
            uploadedWallpapers = uploadedWallpapers.filter(function (u) { return u.name !== name; });
            draw(); toast('Deleted ' + name);
          } catch (err) { toast(err.message, true); }
        });
      });

      document.getElementById('cv-reauto').addEventListener('click', async function () {
        slot.auto_theme = true;
        slot.palette = await computeAdaptivePalette(slot, editMode);
        applyPreviewForSlot(); draw(); toast('Palette re-extracted from wallpaper');
      });

      document.getElementById('cv-save-ap').addEventListener('click', async function (e) {
        var btn = e.currentTarget; btn.disabled = true; btn.textContent = 'Saving…';
        try {
          var mu = document.getElementById('cv-media-url');
          if (mu) slot.media_url = mu.value.trim();
          var r = await apiPost('/ctrl/api/appearance', cfg);
          appearanceCfg = r.config;
          applyPreviewForSlot();
          toast('Saved all 4 profiles & synced Public board!');
          draw();
        } catch (err) { toast(err.message, true); btn.disabled = false; btn.textContent = '💾 Save All 4 Profiles'; }
      });
    }
    draw();
  }

  var qbitState = { filter: 'all', search: '', sort: 'priority', expanded: '', showPrefs: false, timer: null };
  var seerrState = { filter: 'pending', editId: 0 };
  var jfTasksState = { search: '', category: 'All', timer: null };
  var stacksState = { search: '', source: 'all', expanded: {}, jobs: {}, pollTimers: {} };
  var containersUIState = { search: '', stack: 'ALL' };

  function stopDrawerPollers() {
    if (qbitState.timer) { clearInterval(qbitState.timer); qbitState.timer = null; }
    if (jfTasksState.timer) { clearInterval(jfTasksState.timer); jfTasksState.timer = null; }
    Object.keys(stacksState.pollTimers).forEach(function (k) {
      if (stacksState.pollTimers[k]) {
        clearInterval(stacksState.pollTimers[k]);
        delete stacksState.pollTimers[k];
      }
    });
  }

  function switchDrawerTab(tab) {
    currentTab = tab;
    document.querySelectorAll('.cv-tab').forEach(function (b) {
      b.classList.toggle('active', b.getAttribute('data-tab') === tab);
    });
    if (tab !== 'appearance' && previewingPublic) applyActiveAppearance();
    renderDrawerTab(tab);
  }

  function fmtBytes(b) {
    if (!b || b <= 0) return '0 B';
    var u = ['B', 'KB', 'MB', 'GB', 'TB'];
    var i = Math.min(u.length - 1, Math.floor(Math.log(b) / Math.log(1024)));
    return (b / Math.pow(1024, i)).toFixed(i >= 2 ? 2 : 0) + ' ' + u[i];
  }
  function fmtEta(sec) {
    if (sec == null || sec < 0 || sec >= 8640000) return '∞';
    if (sec < 60) return sec + 's';
    var m = Math.floor(sec / 60), h = Math.floor(m / 60), d = Math.floor(h / 24);
    if (d > 0) return d + 'd ' + (h % 24) + 'h';
    if (h > 0) return h + 'h ' + (m % 60) + 'm';
    return m + 'm ' + (sec % 60) + 's';
  }
  function fmtAgo(iso) {
    if (!iso) return 'never';
    var ts = Date.parse(iso);
    if (isNaN(ts)) return '';
    var s = Math.max(0, Math.floor((Date.now() - ts) / 1000));
    if (s < 60) return s + 's ago';
    if (s < 3600) return Math.floor(s / 60) + 'm ago';
    if (s < 86400) return Math.floor(s / 3600) + 'h ago';
    return Math.floor(s / 86400) + 'd ago';
  }
  function fmtDur(sec) {
    if (!sec || sec <= 0) return '';
    if (sec < 1) return '<1s';
    if (sec < 60) return sec.toFixed(1) + 's';
    return Math.floor(sec / 60) + 'm ' + Math.round(sec % 60) + 's';
  }

  function qbitStateInfo(st) {
    var s = String(st || '').toLowerCase();
    if (s === 'forceddl') return { label: 'FORCE DL', cls: 'cv-tag-ok', bar: '' };
    if (s === 'downloading' || s === 'metadl' || s === 'forcedmetadl') return { label: 'DL', cls: 'cv-tag-ok', bar: '' };
    if (s === 'stalleddl') return { label: 'STALL DL', cls: 'cv-tag-warn', bar: '' };
    if (s.indexOf('queued') >= 0) return { label: 'QUEUED', cls: 'cv-tag-sleep', bar: '' };
    if (s === 'uploading' || s === 'forcedup' || s === 'stalledup') return { label: s === 'forcedup' ? 'FORCE SEED' : 'SEED', cls: 'cv-tag-sleep', bar: 'seed' };
    if (s.indexOf('paused') >= 0 || s.indexOf('stopped') >= 0) return { label: 'PAUSED', cls: '', bar: 'paused' };
    if (s.indexOf('checking') >= 0 || s === 'moving' || s === 'allocating') return { label: 'CHECK', cls: 'cv-tag-warn', bar: '' };
    if (s === 'error' || s === 'missingfiles') return { label: 'ERROR', cls: 'cv-tag-hot', bar: 'paused' };
    return { label: String(st || 'OK').toUpperCase(), cls: '', bar: '' };
  }

  async function renderQBitTab(body, silent) {
    try {
      var q = await apiGet('/ctrl/api/qbit/summary');
      if (!q.connected) {
        body.innerHTML = '<div style="color:var(--cv-red)">qBittorrent error: ' + escapeHtml(q.error || 'disconnected') + '</div>';
        return;
      }
      var list = q.torrents || [];
      var cats = q.categories || [];
      var qInfoTxt = (q.queueing_enabled ? ('Queue ON (Max DL ' + q.max_active_downloads + ' · UL ' + q.max_active_uploads + ' · Tot ' + q.max_active_torrents + ')') : 'Queue OFF');
      var capTxt = 'Caps: ↓ ' + (q.dl_limit > 0 ? fmtSpeed(q.dl_limit) : '∞') + ' · ↑ ' + (q.up_limit > 0 ? fmtSpeed(q.up_limit) : '∞');

      body.innerHTML =
        '<div class="cv-tcard cv-glass" style="margin-bottom:10px">' +
          '<div class="cv-tcard-head"><span>QBITTORRENT ' + escapeHtml(q.version || '') + ' · ' + escapeHtml(q.conn_status || 'ok') + '</span><span>' + q.active_count + ' active / ' + q.total_count + ' total</span></div>' +
          '<div class="cv-tcard-main">↓ ' + fmtSpeed(q.dl_speed) + ' · ↑ ' + fmtSpeed(q.up_speed) + '</div>' +
          '<div class="cv-tcard-sub">' + escapeHtml(capTxt) + ' · ' + escapeHtml(qInfoTxt) + '</div>' +
          '<div class="cv-btn-row" style="margin-top:9px">' +
            '<button type="button" class="cv-btn cv-btn-sm" data-qa="pause-all">⏸ Pause All</button>' +
            '<button type="button" class="cv-btn cv-btn-sm" data-qa="resume-all">▶ Resume All</button>' +
            '<button type="button" class="cv-btn cv-btn-sm ' + (q.alt_speed_mode ? 'cv-btn-primary' : '') + '" data-qa="toggle-alt">🐢 Alt: ' + (q.alt_speed_mode ? 'ON' : 'OFF') + '</button>' +
            '<button type="button" class="cv-btn cv-btn-sm ' + (qbitState.showPrefs ? 'cv-btn-primary' : '') + '" id="cv-qb-prefs-btn">⚙ Queue &amp; Caps</button>' +
            '<button type="button" class="cv-btn cv-btn-sm" id="cv-qb-ref">↻</button>' +
          '</div>' +
          (qbitState.showPrefs ? (
            '<div class="cv-expand-pane">' +
              '<label class="cv-check-row" style="margin-top:0"><input type="checkbox" id="cv-qb-qen"' + (q.queueing_enabled ? ' checked' : '') + ' /> Enable Torrent Queueing</label>' +
              '<div class="cv-inline-grid">' +
                '<div><label class="cv-field-label" style="margin-top:0">Max Active DL</label><input type="number" class="cv-input" id="cv-qb-mdl" min="-1" max="500" value="' + q.max_active_downloads + '" /></div>' +
                '<div><label class="cv-field-label" style="margin-top:0">Max Active UL</label><input type="number" class="cv-input" id="cv-qb-mul" min="-1" max="500" value="' + q.max_active_uploads + '" /></div>' +
                '<div><label class="cv-field-label" style="margin-top:0">Max Active Total</label><input type="number" class="cv-input" id="cv-qb-mtot" min="-1" max="500" value="' + q.max_active_torrents + '" /></div>' +
                '<div style="display:flex;align-items:flex-end"><button type="button" class="cv-btn cv-btn-sm cv-btn-primary" style="width:100%" id="cv-qb-save-q">Save Queue Prefs</button></div>' +
              '</div>' +
              '<div class="cv-inline-grid" style="margin-bottom:0">' +
                '<div><label class="cv-field-label" style="margin-top:0">Global DL Cap (KB/s, 0=∞)</label><input type="number" class="cv-input" id="cv-qb-gdl" min="0" value="' + Math.round((q.dl_limit || 0) / 1024) + '" /></div>' +
                '<div><label class="cv-field-label" style="margin-top:0">Global UL Cap (KB/s, 0=∞)</label><input type="number" class="cv-input" id="cv-qb-gul" min="0" value="' + Math.round((q.up_limit || 0) / 1024) + '" /></div>' +
              '</div>' +
              '<div style="margin-top:7px"><button type="button" class="cv-btn cv-btn-sm cv-btn-primary" id="cv-qb-save-g">Apply Global Speed Caps</button></div>' +
            '</div>'
          ) : '') +
        '</div>' +
        '<div class="cv-pill-bar" id="cv-qb-filters">' +
          [
            ['all', 'All (' + q.total_count + ')'],
            ['active', 'Active (' + q.active_count + ')'],
            ['downloading', 'Downloading (' + q.downloading_count + ')'],
            ['queued', 'Queued (' + q.queued_count + ')'],
            ['seeding', 'Seeding (' + q.seeding_count + ')'],
            ['paused', 'Paused (' + q.paused_count + ')']
          ].map(function (f) {
            return '<button type="button" class="cv-pill ' + (qbitState.filter === f[0] ? 'active' : '') + '" data-qbf="' + f[0] + '">' + f[1] + '</button>';
          }).join('') +
        '</div>' +
        '<div class="cv-search-row">' +
          '<input class="cv-input" id="cv-qb-search" style="flex:1" placeholder="Search torrents or categories…" value="' + escapeHtml(qbitState.search) + '" />' +
          '<select class="cv-select" id="cv-qb-sort" style="width:128px">' +
            [['priority', 'Queue #'], ['speed', 'Speed'], ['progress', 'Progress'], ['added', 'Newest'], ['name', 'Name']].map(function (s) {
              return '<option value="' + s[0] + '"' + (qbitState.sort === s[0] ? ' selected' : '') + '>Sort: ' + s[1] + '</option>';
            }).join('') +
          '</select>' +
        '</div>' +
        '<div id="cv-qb-list"></div>';

      async function runQbit(payload, btn) {
        if (btn) btn.disabled = true;
        try {
          var r = await apiPost('/ctrl/api/qbit/action', payload);
          toast(r.message || 'qBittorrent updated');
          setTimeout(function () { if (currentTab === 'qbit') renderQBitTab(body, true); }, 320);
        } catch (err) {
          toast(err.message, true);
          if (btn) btn.disabled = false;
        }
      }

      function drawTorrents() {
        var ql = (qbitState.search || '').toLowerCase().trim();
        var filtered = list.filter(function (t) {
          var st = String(t.state || '').toLowerCase();
          if (qbitState.filter === 'active' && !(t.dlspeed > 0 || t.upspeed > 0 || st === 'downloading' || st === 'forceddl' || st === 'uploading' || st === 'forcedup' || st === 'metadl')) return false;
          if (qbitState.filter === 'downloading' && !(st === 'downloading' || st === 'forceddl' || st === 'metadl' || st === 'forcedmetadl' || st === 'stalleddl' || st === 'allocating' || st === 'checkingdl')) return false;
          if (qbitState.filter === 'queued' && st.indexOf('queued') < 0) return false;
          if (qbitState.filter === 'seeding' && !(st === 'uploading' || st === 'forcedup' || st === 'stalledup' || st === 'checkingup')) return false;
          if (qbitState.filter === 'paused' && !(st.indexOf('paused') >= 0 || st.indexOf('stopped') >= 0)) return false;
          if (ql && !(t.name || '').toLowerCase().includes(ql) && !(t.category || '').toLowerCase().includes(ql) && !(t.tags || '').toLowerCase().includes(ql)) return false;
          return true;
        });

        filtered.sort(function (a, b) {
          if (qbitState.sort === 'speed') return ((b.dlspeed + b.upspeed) - (a.dlspeed + a.upspeed)) || ((a.priority || 9999) - (b.priority || 9999));
          if (qbitState.sort === 'progress') return (a.progress - b.progress) || (b.dlspeed - a.dlspeed);
          if (qbitState.sort === 'added') return (b.added_on || 0) - (a.added_on || 0);
          if (qbitState.sort === 'name') return String(a.name || '').localeCompare(String(b.name || ''));
          var pa = a.priority > 0 ? a.priority : 99999;
          var pb = b.priority > 0 ? b.priority : 99999;
          if (pa !== pb) return pa - pb;
          return (b.dlspeed + b.upspeed) - (a.dlspeed + a.upspeed);
        });

        var listEl = document.getElementById('cv-qb-list');
        if (!listEl) return;
        if (!filtered.length) {
          listEl.innerHTML = '<div class="cv-tcard cv-glass"><div class="cv-row-title">' + (list.length ? 'No torrents match this filter' : 'No torrents in qBittorrent') + '</div><div class="cv-row-sub" style="margin-top:4px">' + (list.length ? 'Try switching to "All" or clearing search.' : 'Active, queued & seeding torrents will appear here with full priority and speed controls.') + '</div></div>';
          return;
        }

        listEl.innerHTML = filtered.map(function (t) {
          var si = qbitStateInfo(t.state);
          var paused = /pause|stop/i.test(t.state || '');
          var pct = Math.max(0, Math.min(100, (t.progress || 0) * 100));
          var isExp = qbitState.expanded === t.hash;
          var hasQueue = t.priority > 0;
          var catOpts = [''].concat(cats);
          if (t.category && catOpts.indexOf(t.category) < 0) catOpts.push(t.category);

          return '<div class="cv-card-block">' +
            '<div class="cv-card-top">' +
              '<div class="cv-row-meta">' +
                '<div class="cv-card-title">' +
                  (hasQueue ? '<span class="cv-prio-badge" title="Queue Position #' + t.priority + '">#' + t.priority + '</span>' : (t.force_start ? '<span class="cv-prio-badge" title="Force Started">⚡</span>' : '')) +
                  escapeHtml(t.name) +
                '</div>' +
                '<div class="cv-card-badges">' +
                  '<span class="cv-tag ' + si.cls + '">' + si.label + '</span>' +
                  (t.category ? '<span class="cv-tag">' + escapeHtml(t.category) + '</span>' : '') +
                  (t.force_start ? '<span class="cv-tag cv-tag-warn">FORCE</span>' : '') +
                  (t.seq_dl ? '<span class="cv-tag cv-tag-sleep">SEQ</span>' : '') +
                  (t.f_l_piece_prio ? '<span class="cv-tag cv-tag-sleep">F/L</span>' : '') +
                  (t.dl_limit > 0 ? '<span class="cv-tag">↓' + fmtSpeed(t.dl_limit) + '</span>' : '') +
                  (t.up_limit > 0 ? '<span class="cv-tag">↑' + fmtSpeed(t.up_limit) + '</span>' : '') +
                '</div>' +
              '</div>' +
              '<div class="cv-row-btns">' +
                (hasQueue ? '<button type="button" class="cv-btn cv-btn-sm" title="Move to Top (#1)" data-qa="top-prio" data-qh="' + escapeHtml(t.hash) + '">⤒</button><button type="button" class="cv-btn cv-btn-sm" title="Priority Up" data-qa="up-prio" data-qh="' + escapeHtml(t.hash) + '">▲</button><button type="button" class="cv-btn cv-btn-sm" title="Priority Down" data-qa="down-prio" data-qh="' + escapeHtml(t.hash) + '">▼</button>' : '') +
                '<button type="button" class="cv-btn cv-btn-sm" title="' + (paused ? 'Resume' : 'Pause') + '" data-qa="' + (paused ? 'resume' : 'pause') + '" data-qh="' + escapeHtml(t.hash) + '">' + (paused ? '▶' : '⏸') + '</button>' +
                '<button type="button" class="cv-btn cv-btn-sm ' + (isExp ? 'cv-btn-primary' : '') + '" title="Granular Controls" data-qb-exp="' + escapeHtml(t.hash) + '">⚙</button>' +
              '</div>' +
            '</div>' +
            '<div class="cv-prog-bar"><div class="cv-prog-fill ' + si.bar + '" style="width:' + pct.toFixed(1) + '%"></div></div>' +
            '<div class="cv-row-sub">' +
              pct.toFixed(1) + '% · ' + fmtBytes(t.completed || Math.round((t.size || 0) * (t.progress || 0))) + ' / ' + fmtBytes(t.size) +
              ' · ↓ ' + fmtSpeed(t.dlspeed) + ' · ↑ ' + fmtSpeed(t.upspeed) +
              (pct < 100 ? (' · ETA ' + fmtEta(t.eta)) : '') +
              ' · R ' + (t.ratio || 0).toFixed(2) + ' · S:' + (t.num_seeds || 0) + ' P:' + (t.num_leechs || 0) +
            '</div>' +
            (isExp ? (
              '<div class="cv-expand-pane">' +
                '<div class="cv-field-label" style="margin-top:0">Queue Priority &amp; Order</div>' +
                '<div class="cv-btn-row" style="margin-bottom:8px">' +
                  '<button type="button" class="cv-btn cv-btn-sm" data-qa="top-prio" data-qh="' + escapeHtml(t.hash) + '">⤒ Top (#1)</button>' +
                  '<button type="button" class="cv-btn cv-btn-sm" data-qa="up-prio" data-qh="' + escapeHtml(t.hash) + '">▲ Up</button>' +
                  '<button type="button" class="cv-btn cv-btn-sm" data-qa="down-prio" data-qh="' + escapeHtml(t.hash) + '">▼ Down</button>' +
                  '<button type="button" class="cv-btn cv-btn-sm" data-qa="bottom-prio" data-qh="' + escapeHtml(t.hash) + '">⤓ Bottom</button>' +
                  '<input type="number" class="cv-num-in" min="1" max="200" placeholder="#" value="' + (t.priority > 0 ? t.priority : 1) + '" data-qb-pnum="' + escapeHtml(t.hash) + '" />' +
                  '<button type="button" class="cv-btn cv-btn-sm cv-btn-primary" data-qb-setp="' + escapeHtml(t.hash) + '">Set #</button>' +
                '</div>' +
                '<div class="cv-field-label">Streaming, Force &amp; Maintenance</div>' +
                '<div class="cv-btn-row" style="margin-bottom:9px">' +
                  '<button type="button" class="cv-btn cv-btn-sm ' + (t.force_start ? 'cv-btn-primary' : '') + '" data-qb-force="' + escapeHtml(t.hash) + '" data-val="' + (!t.force_start) + '">⚡ Force Start: ' + (t.force_start ? 'ON' : 'OFF') + '</button>' +
                  '<button type="button" class="cv-btn cv-btn-sm ' + (t.seq_dl ? 'cv-btn-primary' : '') + '" data-qa="toggle-seq" data-qh="' + escapeHtml(t.hash) + '">Sequential: ' + (t.seq_dl ? 'ON' : 'OFF') + '</button>' +
                  '<button type="button" class="cv-btn cv-btn-sm ' + (t.f_l_piece_prio ? 'cv-btn-primary' : '') + '" data-qa="toggle-flp" data-qh="' + escapeHtml(t.hash) + '">1st/Last: ' + (t.f_l_piece_prio ? 'ON' : 'OFF') + '</button>' +
                  '<button type="button" class="cv-btn cv-btn-sm" data-qa="recheck" data-qh="' + escapeHtml(t.hash) + '">🔄 Recheck</button>' +
                  '<button type="button" class="cv-btn cv-btn-sm" data-qa="reannounce" data-qh="' + escapeHtml(t.hash) + '">📡 Reannounce</button>' +
                '</div>' +
                '<div class="cv-inline-grid">' +
                  '<div><label class="cv-field-label" style="margin-top:0">Category</label>' +
                    '<select class="cv-select" data-qb-cat="' + escapeHtml(t.hash) + '">' +
                      catOpts.map(function (c) { return '<option value="' + escapeHtml(c) + '"' + (c === (t.category || '') ? ' selected' : '') + '>' + escapeHtml(c || '(none)') + '</option>'; }).join('') +
                    '</select></div>' +
                  '<div style="display:flex;gap:6px">' +
                    '<div style="flex:1"><label class="cv-field-label" style="margin-top:0">DL KB/s (0=∞)</label><input type="number" class="cv-input" min="0" value="' + Math.round((t.dl_limit || 0) / 1024) + '" data-qb-dl="' + escapeHtml(t.hash) + '" /></div>' +
                    '<div style="flex:1"><label class="cv-field-label" style="margin-top:0">UL KB/s (0=∞)</label><input type="number" class="cv-input" min="0" value="' + Math.round((t.up_limit || 0) / 1024) + '" data-qb-ul="' + escapeHtml(t.hash) + '" /></div>' +
                  '</div>' +
                '</div>' +
                '<div class="cv-btn-row" style="justify-content:space-between">' +
                  '<button type="button" class="cv-btn cv-btn-sm cv-btn-primary" data-qb-lim="' + escapeHtml(t.hash) + '">Apply Speed Limits</button>' +
                  '<div class="cv-btn-row">' +
                    '<button type="button" class="cv-btn cv-btn-sm cv-btn-danger" data-qb-del="' + escapeHtml(t.hash) + '" data-delfiles="false" data-tname="' + escapeHtml(t.name) + '">🗑 Remove</button>' +
                    '<button type="button" class="cv-btn cv-btn-sm cv-btn-danger" data-qb-del="' + escapeHtml(t.hash) + '" data-delfiles="true" data-tname="' + escapeHtml(t.name) + '">🔥 Delete + Files</button>' +
                  '</div>' +
                '</div>' +
              '</div>'
            ) : '') +
          '</div>';
        }).join('');

        listEl.querySelectorAll('[data-qb-exp]').forEach(function (b) {
          b.addEventListener('click', function () {
            var h = b.getAttribute('data-qb-exp');
            qbitState.expanded = (qbitState.expanded === h) ? '' : h;
            drawTorrents();
          });
        });
        listEl.querySelectorAll('button[data-qa]').forEach(function (b) {
          b.addEventListener('click', function () {
            runQbit({ action: b.getAttribute('data-qa'), hash: b.getAttribute('data-qh') || '' }, b);
          });
        });
        listEl.querySelectorAll('[data-qb-setp]').forEach(function (b) {
          b.addEventListener('click', function () {
            var h = b.getAttribute('data-qb-setp');
            var inp = listEl.querySelector('[data-qb-pnum="' + h + '"]');
            var num = inp ? parseInt(inp.value, 10) : 1;
            runQbit({ action: 'set-prio', hash: h, target_priority: num }, b);
          });
        });
        listEl.querySelectorAll('[data-qb-force]').forEach(function (b) {
          b.addEventListener('click', function () {
            runQbit({ action: 'force-start', hash: b.getAttribute('data-qb-force'), value: b.getAttribute('data-val') === 'true' }, b);
          });
        });
        listEl.querySelectorAll('[data-qb-cat]').forEach(function (sel) {
          sel.addEventListener('change', function () {
            runQbit({ action: 'set-category', hash: sel.getAttribute('data-qb-cat'), category: sel.value });
          });
        });
        listEl.querySelectorAll('[data-qb-lim]').forEach(function (b) {
          b.addEventListener('click', function () {
            var h = b.getAttribute('data-qb-lim');
            var dlIn = listEl.querySelector('[data-qb-dl="' + h + '"]');
            var ulIn = listEl.querySelector('[data-qb-ul="' + h + '"]');
            var dlB = Math.max(0, parseInt((dlIn && dlIn.value) || '0', 10) || 0) * 1024;
            var ulB = Math.max(0, parseInt((ulIn && ulIn.value) || '0', 10) || 0) * 1024;
            runQbit({ action: 'set-limits', hash: h, dl_limit: dlB, up_limit: ulB }, b);
          });
        });
        listEl.querySelectorAll('[data-qb-del]').forEach(function (b) {
          b.addEventListener('click', function () {
            var h = b.getAttribute('data-qb-del');
            var delFiles = b.getAttribute('data-delfiles') === 'true';
            var nm = b.getAttribute('data-tname') || 'this torrent';
            var prompt = delFiles
              ? ('PERMANENTLY DELETE "' + nm + '" AND ALL ITS DOWNLOADED FILES FROM DISK?')
              : ('Remove "' + nm + '" from qBittorrent? (Files on disk will be kept)');
            if (!confirm(prompt)) return;
            runQbit({ action: 'delete', hash: h, delete_files: delFiles }, b);
          });
        });
      }

      drawTorrents();

      body.querySelectorAll('.cv-tcard button[data-qa]').forEach(function (b) {
        b.addEventListener('click', function () { runQbit({ action: b.getAttribute('data-qa'), hash: '' }, b); });
      });
      var prefBtn = document.getElementById('cv-qb-prefs-btn');
      if (prefBtn) prefBtn.addEventListener('click', function () { qbitState.showPrefs = !qbitState.showPrefs; renderQBitTab(body, true); });
      var refBtn = document.getElementById('cv-qb-ref');
      if (refBtn) refBtn.addEventListener('click', function () { renderQBitTab(body, false); });
      var saveQ = document.getElementById('cv-qb-save-q');
      if (saveQ) saveQ.addEventListener('click', function () {
        runQbit({
          action: 'set-queue-prefs',
          queueing_enabled: document.getElementById('cv-qb-qen').checked,
          max_active_downloads: parseInt(document.getElementById('cv-qb-mdl').value, 10),
          max_active_uploads: parseInt(document.getElementById('cv-qb-mul').value, 10),
          max_active_torrents: parseInt(document.getElementById('cv-qb-mtot').value, 10)
        }, saveQ);
      });
      var saveG = document.getElementById('cv-qb-save-g');
      if (saveG) saveG.addEventListener('click', function () {
        var gdl = Math.max(0, parseInt(document.getElementById('cv-qb-gdl').value || '0', 10) || 0) * 1024;
        var gul = Math.max(0, parseInt(document.getElementById('cv-qb-gul').value || '0', 10) || 0) * 1024;
        runQbit({ action: 'set-global-limits', dl_limit: gdl, up_limit: gul }, saveG);
      });
      body.querySelectorAll('[data-qbf]').forEach(function (p) {
        p.addEventListener('click', function () {
          qbitState.filter = p.getAttribute('data-qbf');
          body.querySelectorAll('[data-qbf]').forEach(function (x) { x.classList.toggle('active', x === p); });
          drawTorrents();
        });
      });
      var sIn = document.getElementById('cv-qb-search');
      if (sIn) sIn.addEventListener('input', function () { qbitState.search = sIn.value; drawTorrents(); });
      var sSel = document.getElementById('cv-qb-sort');
      if (sSel) sSel.addEventListener('change', function () { qbitState.sort = sSel.value; drawTorrents(); });

      if (!qbitState.timer) {
        qbitState.timer = setInterval(function () {
          var dr = document.getElementById('cv-drawer');
          if (!dr || !dr.classList.contains('open') || currentTab !== 'qbit' || document.visibilityState !== 'visible') return;
          var ae = document.activeElement;
          if (ae && body.contains(ae) && (ae.tagName === 'INPUT' || ae.tagName === 'SELECT')) return;
          renderQBitTab(body, true);
        }, 5000);
      }
    } catch (err) {
      if (!silent) body.innerHTML = '<div style="color:var(--cv-red)">' + escapeHtml(err.message) + '</div>';
    }
  }

  function seerrStatusMeta(st) {
    if (st === 1) return { label: 'PENDING', cls: 'cv-tag-warn' };
    if (st === 2) return { label: 'APPROVED', cls: 'cv-tag-sleep' };
    if (st === 3) return { label: 'DECLINED', cls: 'cv-tag-hot' };
    if (st === 4) return { label: 'FAILED', cls: 'cv-tag-hot' };
    if (st === 5) return { label: 'COMPLETED', cls: 'cv-tag-ok' };
    return { label: 'STATUS ' + st, cls: '' };
  }

  async function renderSeerrTab(body) {
    try {
      var ov = await apiGet('/ctrl/api/seerr/requests?filter=' + encodeURIComponent(seerrState.filter) + '&take=25');
      var cnt = ov.counts || {};
      var list = ov.requests || [];
      var radarrs = ov.radarr_servers || [];
      var sonarrs = ov.sonarr_servers || [];

      function getServersFor(type) { return type === 'tv' ? sonarrs : radarrs; }
      function pickServer(type, id, is4k) {
        var srvs = getServersFor(type);
        if (!srvs.length) return null;
        if (id != null) {
          for (var i = 0; i < srvs.length; i++) if (srvs[i].id === id) return srvs[i];
        }
        for (var j = 0; j < srvs.length; j++) if (srvs[j].is_default && srvs[j].is4k === !!is4k) return srvs[j];
        for (var k = 0; k < srvs.length; k++) if (srvs[k].is_default) return srvs[k];
        return srvs[0];
      }
      function lookupProfileName(srv, pid) {
        if (!srv || pid == null) return '';
        for (var i = 0; i < (srv.profiles || []).length; i++) if (srv.profiles[i].id === pid) return srv.profiles[i].name;
        return '#' + pid;
      }
      function lookupTagNames(srv, ids) {
        if (!srv || !ids || !ids.length) return [];
        return ids.map(function (id) {
          for (var i = 0; i < (srv.tags || []).length; i++) if (srv.tags[i].id === id) return srv.tags[i].label || srv.tags[i].name;
          return '#' + id;
        });
      }

      var filters = [
        ['pending', 'Pending (' + (cnt.pending || 0) + ')'],
        ['approved', 'Approved (' + (cnt.approved || 0) + ')'],
        ['processing', 'Processing (' + (cnt.processing || 0) + ')'],
        ['failed', 'Failed'],
        ['available', 'Available (' + (cnt.available || 0) + ')'],
        ['all', 'All (' + (cnt.total || 0) + ')']
      ];

      body.innerHTML =
        '<div class="cv-btn-row" style="justify-content:space-between;margin-bottom:8px">' +
          '<div class="cv-pill-bar" style="margin-bottom:0">' +
            filters.map(function (f) {
              return '<button type="button" class="cv-pill ' + (seerrState.filter === f[0] ? 'active' : '') + '" data-sf="' + f[0] + '">' + f[1] + '</button>';
            }).join('') +
          '</div>' +
          '<button type="button" class="cv-btn cv-btn-sm" id="cv-seerr-ref">↻</button>' +
        '</div>' +
        '<div id="cv-seerr-list"></div>';

      function drawRequests() {
        var listEl = document.getElementById('cv-seerr-list');
        if (!listEl) return;
        if (!list.length) {
          listEl.innerHTML = '<div class="cv-tcard cv-glass"><div class="cv-row-title">' +
            (seerrState.filter === 'pending' ? 'No pending Jellyseerr requests 🎉' : 'No requests in "' + escapeHtml(seerrState.filter) + '"') +
            '</div><div class="cv-row-sub" style="margin-top:4px;white-space:normal">' +
            (seerrState.filter === 'pending' ? 'When a new movie or show request arrives, click Edit to change Root Folder, Quality Profile, Tags or Seasons before approving right here.' : 'Switch filter tabs above to view other requests.') +
            '</div></div>';
          return;
        }

        listEl.innerHTML = list.map(function (r) {
          var sm = seerrStatusMeta(r.status);
          var srv = pickServer(r.type, r.server_id, r.is4k);
          var profName = lookupProfileName(srv, r.profile_id != null ? r.profile_id : (srv ? srv.active_profile_id : null));
          var folder = r.root_folder || (srv ? srv.active_directory : '');
          var tagLabels = lookupTagNames(srv, r.tags);
          var isPending = r.status === 1;
          var isEditing = isPending && seerrState.editId === r.id;

          return '<div class="cv-card-block" data-seerr-card="' + r.id + '">' +
            '<div class="cv-card-top">' +
              '<div class="cv-row-meta">' +
                '<div class="cv-card-title">' + escapeHtml(r.title) + (r.year ? (' (' + escapeHtml(r.year) + ')') : '') + '</div>' +
                '<div class="cv-card-badges">' +
                  '<span class="cv-tag ' + sm.cls + '">' + sm.label + '</span>' +
                  '<span class="cv-tag">' + escapeHtml((r.type || 'movie').toUpperCase()) + (r.is4k ? ' 4K' : '') + '</span>' +
                  (profName ? '<span class="cv-tag">' + escapeHtml(profName) + '</span>' : '') +
                  (folder ? '<span class="cv-tag cv-tag-sleep">' + escapeHtml(folder) + '</span>' : '') +
                  tagLabels.map(function (tg) { return '<span class="cv-tag">#' + escapeHtml(tg) + '</span>'; }).join('') +
                '</div>' +
                '<div class="cv-row-sub" style="margin-top:4px">by ' + escapeHtml(r.requested_by || 'user') + ' · #' + r.id + (r.seasons && r.seasons.length ? (' · Seasons: ' + r.seasons.join(', ')) : '') + ' · ' + fmtAgo(r.created_at) + '</div>' +
              '</div>' +
              '<div class="cv-row-btns">' +
                (isPending
                  ? '<button type="button" class="cv-btn cv-btn-sm ' + (isEditing ? 'cv-btn-primary' : '') + '" data-seerr-edit="' + r.id + '">' + (isEditing ? 'Close' : '✏️ Edit') + '</button>' +
                    '<button type="button" class="cv-btn cv-btn-sm cv-btn-primary" data-sid="' + r.id + '" data-sa="approve" title="Approve with current settings">✓</button>' +
                    '<button type="button" class="cv-btn cv-btn-sm cv-btn-danger" data-sid="' + r.id + '" data-sa="decline" title="Decline">✕</button>'
                  : (r.status === 4 ? '<button type="button" class="cv-btn cv-btn-sm cv-btn-primary" data-sid="' + r.id + '" data-sa="retry">↻ Retry</button>' : '') +
                    '<button type="button" class="cv-btn cv-btn-sm cv-btn-danger" data-sid="' + r.id + '" data-sa="delete" title="Delete request">🗑</button>') +
              '</div>' +
            '</div>' +
            (isEditing ? '<div class="cv-expand-pane" id="cv-seerr-editor-' + r.id + '"></div>' : '') +
          '</div>';
        }).join('');

        // Mount inline editor for currently expanded pending request
        if (seerrState.editId > 0) {
          var editReq = null;
          for (var i = 0; i < list.length; i++) if (list[i].id === seerrState.editId && list[i].status === 1) { editReq = list[i]; break; }
          if (editReq) mountSeerrEditor(editReq);
        }

        listEl.querySelectorAll('[data-seerr-edit]').forEach(function (b) {
          b.addEventListener('click', function () {
            var id = Number(b.getAttribute('data-seerr-edit'));
            seerrState.editId = (seerrState.editId === id) ? 0 : id;
            drawRequests();
          });
        });
        listEl.querySelectorAll('button[data-sid]').forEach(function (b) {
          b.addEventListener('click', async function () {
            var id = Number(b.getAttribute('data-sid'));
            var act = b.getAttribute('data-sa');
            if (act === 'delete' && !confirm('Delete Jellyseerr request #' + id + '?')) return;
            b.disabled = true;
            try {
              var res = await apiPost('/ctrl/api/seerr/respond', { id: id, action: act });
              toast(res.message);
              if (seerrState.editId === id) seerrState.editId = 0;
              renderSeerrTab(body);
            } catch (err) { toast(err.message, true); b.disabled = false; }
          });
        });
      }

      function mountSeerrEditor(r) {
        var host = document.getElementById('cv-seerr-editor-' + r.id);
        if (!host) return;
        var srvs = getServersFor(r.type);
        var curSrv = pickServer(r.type, r.server_id, r.is4k);
        var state = {
          serverId: curSrv ? curSrv.id : 0,
          profileId: r.profile_id != null ? r.profile_id : (curSrv ? curSrv.active_profile_id : 1),
          rootFolder: r.root_folder || (curSrv ? curSrv.active_directory : ''),
          langProfileId: r.language_profile_id || null,
          tags: (r.tags || []).slice(),
          seasons: (r.seasons || []).slice()
        };
        var seasonChoices = [];
        var seenS = {};
        (r.all_seasons || []).concat(r.seasons || []).forEach(function (sn) {
          if (sn > 0 && !seenS[sn]) { seenS[sn] = true; seasonChoices.push(sn); }
        });
        seasonChoices.sort(function (a, b) { return a - b; });

        function drawForm() {
          var s = pickServer(r.type, state.serverId, r.is4k) || { profiles: [], root_folders: [], tags: [], language_profiles: [] };
          var folders = (s.root_folders || []).slice();
          if (state.rootFolder && folders.indexOf(state.rootFolder) < 0) folders.unshift(state.rootFolder);

          host.innerHTML =
            '<div class="cv-inline-grid">' +
              (srvs.length > 1
                ? '<div><label class="cv-field-label" style="margin-top:0">Server</label><select class="cv-select" id="cv-se-srv">' +
                    srvs.map(function (x) { return '<option value="' + x.id + '"' + (x.id === state.serverId ? ' selected' : '') + '>' + escapeHtml(x.name) + (x.is4k ? ' (4K)' : '') + '</option>'; }).join('') +
                  '</select></div>'
                : '') +
              '<div><label class="cv-field-label" style="margin-top:0">Quality Profile</label><select class="cv-select" id="cv-se-prof">' +
                (s.profiles || []).map(function (p) { return '<option value="' + p.id + '"' + (p.id === state.profileId ? ' selected' : '') + '>' + escapeHtml(p.name) + '</option>'; }).join('') +
              '</select></div>' +
              '<div style="' + (srvs.length <= 1 ? '' : 'grid-column:1 / -1') + '"><label class="cv-field-label" style="margin-top:0">Root Folder</label><select class="cv-select" id="cv-se-rf">' +
                folders.map(function (rf) { return '<option value="' + escapeHtml(rf) + '"' + (rf === state.rootFolder ? ' selected' : '') + '>' + escapeHtml(rf) + '</option>'; }).join('') +
              '</select></div>' +
              ((s.language_profiles && s.language_profiles.length)
                ? '<div><label class="cv-field-label" style="margin-top:0">Language Profile</label><select class="cv-select" id="cv-se-lp"><option value="">Default</option>' +
                    s.language_profiles.map(function (lp) { return '<option value="' + lp.id + '"' + (lp.id === state.langProfileId ? ' selected' : '') + '>' + escapeHtml(lp.name) + '</option>'; }).join('') +
                  '</select></div>'
                : '') +
            '</div>' +
            ((s.tags && s.tags.length)
              ? '<div class="cv-field-label">Tags</div><div class="cv-chip-row">' +
                  s.tags.map(function (tg) {
                    var on = state.tags.indexOf(tg.id) >= 0;
                    return '<button type="button" class="cv-chip-toggle ' + (on ? 'on' : '') + '" data-se-tag="' + tg.id + '">' + escapeHtml(tg.label || tg.name) + '</button>';
                  }).join('') +
                '</div>'
              : '') +
            (r.type === 'tv' && seasonChoices.length
              ? '<div class="cv-field-label">Seasons</div><div class="cv-chip-row">' +
                  seasonChoices.map(function (sn) {
                    var on = state.seasons.indexOf(sn) >= 0;
                    return '<button type="button" class="cv-chip-toggle ' + (on ? 'on' : '') + '" data-se-sn="' + sn + '">S' + sn + '</button>';
                  }).join('') +
                '</div>'
              : '') +
            '<div class="cv-btn-row" style="justify-content:space-between;margin-top:6px">' +
              '<button type="button" class="cv-btn cv-btn-sm cv-btn-danger" id="cv-se-del">🗑 Delete</button>' +
              '<div class="cv-btn-row">' +
                '<button type="button" class="cv-btn cv-btn-sm" id="cv-se-save">💾 Save Only</button>' +
                '<button type="button" class="cv-btn cv-btn-sm cv-btn-primary" id="cv-se-save-app">✅ Save &amp; Approve</button>' +
              '</div>' +
            '</div>';

          var srvEl = document.getElementById('cv-se-srv');
          if (srvEl) srvEl.addEventListener('change', function () {
            state.serverId = Number(srvEl.value);
            var ns = pickServer(r.type, state.serverId, r.is4k);
            if (ns) { state.profileId = ns.active_profile_id; state.rootFolder = ns.active_directory; state.tags = []; }
            drawForm();
          });
          var profEl = document.getElementById('cv-se-prof');
          if (profEl) profEl.addEventListener('change', function () { state.profileId = Number(profEl.value); });
          var rfEl = document.getElementById('cv-se-rf');
          if (rfEl) rfEl.addEventListener('change', function () { state.rootFolder = rfEl.value; });
          var lpEl = document.getElementById('cv-se-lp');
          if (lpEl) lpEl.addEventListener('change', function () { state.langProfileId = lpEl.value ? Number(lpEl.value) : null; });
          host.querySelectorAll('[data-se-tag]').forEach(function (b) {
            b.addEventListener('click', function () {
              var tid = Number(b.getAttribute('data-se-tag'));
              var idx = state.tags.indexOf(tid);
              if (idx >= 0) state.tags.splice(idx, 1); else state.tags.push(tid);
              b.classList.toggle('on', idx < 0);
            });
          });
          host.querySelectorAll('[data-se-sn]').forEach(function (b) {
            b.addEventListener('click', function () {
              var sn = Number(b.getAttribute('data-se-sn'));
              var idx = state.seasons.indexOf(sn);
              if (idx >= 0) state.seasons.splice(idx, 1); else state.seasons.push(sn);
              state.seasons.sort(function (a, b2) { return a - b2; });
              b.classList.toggle('on', idx < 0);
            });
          });

          async function submitEdit(approveAfter, btn) {
            btn.disabled = true;
            try {
              var res = await apiPost('/ctrl/api/seerr/edit', {
                id: r.id,
                media_type: r.type,
                server_id: state.serverId,
                profile_id: state.profileId,
                root_folder: state.rootFolder,
                language_profile_id: state.langProfileId,
                tags: state.tags,
                seasons: state.seasons,
                approve_after: approveAfter
              });
              toast(res.message);
              seerrState.editId = 0;
              renderSeerrTab(body);
            } catch (err) { toast(err.message, true); btn.disabled = false; }
          }
          document.getElementById('cv-se-save').addEventListener('click', function (e) { submitEdit(false, e.currentTarget); });
          document.getElementById('cv-se-save-app').addEventListener('click', function (e) { submitEdit(true, e.currentTarget); });
          document.getElementById('cv-se-del').addEventListener('click', async function (e) {
            if (!confirm('Delete Jellyseerr request #' + r.id + '?')) return;
            e.currentTarget.disabled = true;
            try { var res = await apiPost('/ctrl/api/seerr/respond', { id: r.id, action: 'delete' }); toast(res.message); seerrState.editId = 0; renderSeerrTab(body); }
            catch (err) { toast(err.message, true); e.currentTarget.disabled = false; }
          });
        }
        drawForm();
      }

      drawRequests();

      body.querySelectorAll('[data-sf]').forEach(function (p) {
        p.addEventListener('click', function () {
          seerrState.filter = p.getAttribute('data-sf');
          seerrState.editId = 0;
          renderSeerrTab(body);
        });
      });
      var sRef = document.getElementById('cv-seerr-ref');
      if (sRef) sRef.addEventListener('click', function () { renderSeerrTab(body); });
    } catch (err) {
      body.innerHTML = '<div style="color:var(--cv-red)">' + escapeHtml(err.message) + '</div>';
    }
  }

  async function renderAppsTab(body) {
    body.innerHTML =
      '<div class="cv-section-h">Jellyfin Active Streams</div><div id="cv-jf-sessions"><div class="cv-row-sub">Checking active streams…</div></div>' +
      '<div class="cv-section-h" style="display:flex;justify-content:space-between;align-items:center">' +
        '<span id="cv-jf-tasks-head">Jellyfin Scheduled Tasks</span>' +
        '<button type="button" class="cv-btn cv-btn-sm" id="cv-jf-tasks-ref">↻ Refresh</button>' +
      '</div>' +
      '<div class="cv-search-row"><input class="cv-input" id="cv-jf-task-q" placeholder="Filter tasks (scan, trickplay, intro, trakt, clean)…" value="' + escapeHtml(jfTasksState.search) + '" /></div>' +
      '<div class="cv-pill-bar" id="cv-jf-task-cats"></div>' +
      '<div class="cv-tasks-scroll" id="cv-jf-tasks-list"><div class="cv-row-sub">Loading scheduled tasks…</div></div>' +
      '<div class="cv-section-h">Media &amp; Manga Library Scans</div>' +
      '<div class="cv-grid-2">' +
        '<button class="cv-btn" data-app="jellyfin" data-act="scan">🎬 Jellyfin Scan</button>' +
        '<button class="cv-btn" data-app="komga" data-act="scan">📚 Komga Scan</button>' +
        '<button class="cv-btn" data-app="kavita" data-act="scan">📖 Kavita Scan</button>' +
        '<button class="cv-btn" data-app="gluetun" data-act="restart">🛡 Restart Gluetun VPN</button>' +
      '</div>' +
      '<div class="cv-section-h">Arr Suite &amp; Subtitles</div>' +
      '<div class="cv-grid-2">' +
        '<button class="cv-btn" data-app="sonarr" data-act="rss">📺 Sonarr RSS Sync</button>' +
        '<button class="cv-btn" data-app="sonarr" data-act="downloads">📺 Sonarr Downloads</button>' +
        '<button class="cv-btn" data-app="radarr" data-act="rss">🎞 Radarr RSS Sync</button>' +
        '<button class="cv-btn" data-app="radarr" data-act="downloads">🎞 Radarr Downloads</button>' +
        '<button class="cv-btn" data-app="lidarr" data-act="rss">🎵 Lidarr RSS Sync</button>' +
        '<button class="cv-btn" data-app="prowlarr" data-act="sync">🔍 Prowlarr Sync Apps</button>' +
        '<button class="cv-btn" data-app="bazarr" data-act="all">💬 Bazarr Missing Subs</button>' +
      '</div>' +
      '<div class="cv-section-h">Photos (Immich &amp; PhotoPrism)</div>' +
      '<div class="cv-grid-2">' +
        '<button class="cv-btn" data-app="immich" data-act="pause">⏸ Immich Pause Jobs</button>' +
        '<button class="cv-btn" data-app="immich" data-act="resume">▶ Immich Resume Jobs</button>' +
        '<button class="cv-btn" data-app="photoprism" data-act="index">📸 PhotoPrism Index</button>' +
        '<button class="cv-btn" data-app="photoprism" data-act="purge">🧹 PhotoPrism Purge</button>' +
      '</div>' +
      '<div class="cv-section-h">Host Maintenance (SSD-Only)</div>' +
      '<div class="cv-tcard cv-glass">' +
        '<div class="cv-row-sub" style="margin-bottom:8px;white-space:normal">Trims OS NVMe (/) &amp; proxshare-ssd ONLY — never wakes HDDs. Host reboot/shutdown remain exclusively in OpenMediaVault (:8080).</div>' +
        '<div style="display:flex;gap:8px;flex-wrap:wrap"><button class="cv-btn cv-btn-primary" id="cv-fstrim-btn">⚡ Run SSD fstrim</button>' +
        '<a class="cv-btn" href="http://192.168.1.100:8080" target="_blank" rel="noopener">Open OMV (:8080)</a></div>' +
      '</div>';

    body.querySelectorAll('button[data-app]').forEach(function (b) {
      b.addEventListener('click', async function () {
        var app = b.getAttribute('data-app'), act = b.getAttribute('data-act');
        if (app === 'gluetun' && !confirm('Restart Gluetun VPN container?')) return;
        b.disabled = true;
        try { var r = await apiPost('/ctrl/api/apps/trigger', { app: app, action: act }); toast(r.message); }
        catch (err) { toast(err.message, true); }
        b.disabled = false;
      });
    });
    document.getElementById('cv-fstrim-btn').addEventListener('click', async function (e) {
      var b = e.currentTarget; b.disabled = true; b.textContent = 'Trimming SSDs…';
      try { var r = await apiPost('/ctrl/api/host/fstrim', {}); toast(r.message || 'SSD fstrim complete'); }
      catch (err) { toast(err.message, true); }
      b.disabled = false; b.textContent = '⚡ Run SSD fstrim';
    });

    // Jellyfin Scheduled Tasks loader + live progress poller
    var cachedTasks = [];
    function drawTasks() {
      var catsEl = document.getElementById('cv-jf-task-cats');
      var listEl = document.getElementById('cv-jf-tasks-list');
      var headEl = document.getElementById('cv-jf-tasks-head');
      if (!catsEl || !listEl) return;

      var runningCount = cachedTasks.filter(function (t) { return t.state === 'Running'; }).length;
      if (headEl) headEl.textContent = 'Jellyfin Scheduled Tasks (' + cachedTasks.length + (runningCount ? (' · ' + runningCount + ' Running') : '') + ')';

      var seenCats = {}, catList = ['All'];
      if (runningCount > 0) catList.push('Running');
      cachedTasks.forEach(function (t) {
        if (t.category && !seenCats[t.category]) { seenCats[t.category] = true; catList.push(t.category); }
      });
      if (catList.indexOf(jfTasksState.category) < 0) jfTasksState.category = 'All';

      catsEl.innerHTML = catList.map(function (c) {
        return '<button type="button" class="cv-pill ' + (jfTasksState.category === c ? 'active' : '') + '" data-jfc="' + escapeHtml(c) + '">' + escapeHtml(c) + '</button>';
      }).join('');
      catsEl.querySelectorAll('[data-jfc]').forEach(function (p) {
        p.addEventListener('click', function () { jfTasksState.category = p.getAttribute('data-jfc'); drawTasks(); });
      });

      var ql = (jfTasksState.search || '').toLowerCase().trim();
      var shown = cachedTasks.filter(function (t) {
        if (jfTasksState.category === 'Running' && t.state !== 'Running') return false;
        if (jfTasksState.category !== 'All' && jfTasksState.category !== 'Running' && t.category !== jfTasksState.category) return false;
        if (ql && !(t.name || '').toLowerCase().includes(ql) && !(t.category || '').toLowerCase().includes(ql) && !(t.description || '').toLowerCase().includes(ql)) return false;
        return true;
      });

      if (!shown.length) {
        listEl.innerHTML = '<div class="cv-row-sub" style="padding:6px 2px">No matching Jellyfin scheduled tasks.</div>';
        return;
      }

      listEl.innerHTML = shown.map(function (t) {
        var isRun = t.state === 'Running';
        var isCanc = t.state === 'Cancelling';
        var pct = (t.progress != null && isRun) ? Math.max(0, Math.min(100, t.progress)) : 0;
        var stCls = isRun ? 'cv-tag-ok' : (isCanc ? 'cv-tag-warn' : '');
        var stLbl = isRun ? ('RUNNING' + (t.progress != null ? (' ' + pct.toFixed(0) + '%') : '')) : String(t.state || 'IDLE').toUpperCase();
        var lastInfo = t.last_end ? ('Last: ' + (t.last_status || 'Done') + ' · ' + fmtAgo(t.last_end) + (t.last_duration_sec ? (' (' + fmtDur(t.last_duration_sec) + ')') : '')) : 'Never run';

        return '<div class="cv-card-block" style="padding:8px 10px;margin-bottom:6px">' +
          '<div class="cv-card-top">' +
            '<div class="cv-row-meta">' +
              '<div class="cv-card-title">' + escapeHtml(t.name) + '</div>' +
              '<div class="cv-card-badges">' +
                '<span class="cv-tag">' + escapeHtml(t.category) + '</span>' +
                '<span class="cv-tag ' + stCls + '">' + stLbl + '</span>' +
              '</div>' +
              (t.description ? '<div class="cv-row-sub" style="white-space:normal;margin-top:3px">' + escapeHtml(t.description) + '</div>' : '') +
              '<div class="cv-row-sub" style="margin-top:2px;opacity:0.85">' + escapeHtml(lastInfo) + '</div>' +
            '</div>' +
            '<div class="cv-row-btns">' +
              (isRun
                ? '<button type="button" class="cv-btn cv-btn-sm cv-btn-danger" data-jft-act="stop" data-jft-id="' + escapeHtml(t.id) + '" data-jft-name="' + escapeHtml(t.name) + '">⏹ Stop</button>'
                : '<button type="button" class="cv-btn cv-btn-sm cv-btn-primary" data-jft-act="start" data-jft-id="' + escapeHtml(t.id) + '" data-jft-name="' + escapeHtml(t.name) + '"' + (isCanc ? ' disabled' : '') + '>▶ Run</button>') +
            '</div>' +
          '</div>' +
          (isRun ? '<div class="cv-prog-bar"><div class="cv-prog-fill" style="width:' + Math.max(4, pct).toFixed(1) + '%"></div></div>' : '') +
        '</div>';
      }).join('');

      listEl.querySelectorAll('[data-jft-act]').forEach(function (b) {
        b.addEventListener('click', async function () {
          var tid = b.getAttribute('data-jft-id'), act = b.getAttribute('data-jft-act'), nm = b.getAttribute('data-jft-name');
          b.disabled = true;
          try {
            await apiPost('/ctrl/api/apps/jellyfin/tasks/action', { task_id: tid, action: act });
            toast((act === 'start' ? 'Started: ' : 'Stopping: ') + nm);
            setTimeout(loadTasks, 350);
          } catch (err) { toast(err.message, true); b.disabled = false; }
        });
      });
    }

    async function loadTasks() {
      try {
        var d = await apiGet('/ctrl/api/apps/jellyfin/tasks');
        cachedTasks = d.tasks || [];
        drawTasks();
        var anyRunning = cachedTasks.some(function (t) { return t.state === 'Running' || t.state === 'Cancelling'; });
        if (anyRunning && !jfTasksState.timer) {
          jfTasksState.timer = setInterval(function () {
            var dr = document.getElementById('cv-drawer');
            if (!dr || !dr.classList.contains('open') || currentTab !== 'apps' || document.visibilityState !== 'visible') {
              clearInterval(jfTasksState.timer); jfTasksState.timer = null; return;
            }
            loadTasks();
          }, 3000);
        } else if (!anyRunning && jfTasksState.timer) {
          clearInterval(jfTasksState.timer); jfTasksState.timer = null;
        }
      } catch (err) {
        var el = document.getElementById('cv-jf-tasks-list');
        if (el) el.innerHTML = '<div style="color:var(--cv-red);font-size:12px">' + escapeHtml(err.message) + '</div>';
      }
    }

    var tq = document.getElementById('cv-jf-task-q');
    if (tq) tq.addEventListener('input', function () { jfTasksState.search = tq.value; drawTasks(); });
    var tr = document.getElementById('cv-jf-tasks-ref');
    if (tr) tr.addEventListener('click', loadTasks);
    loadTasks();

    try {
      var jf = await apiGet('/ctrl/api/apps/jellyfin/sessions');
      var list = jf.sessions || [], el = document.getElementById('cv-jf-sessions');
      if (!el) return;
      if (!list.length) el.innerHTML = '<div class="cv-row-sub" style="padding:4px 0">No active Jellyfin playback sessions.</div>';
      else {
        el.innerHTML = list.map(function (s) {
          return '<div class="cv-list-row"><div class="cv-row-meta"><div class="cv-row-title">' + escapeHtml(s.title) + '</div>' +
            '<div class="cv-row-sub">' + escapeHtml(s.user) + ' · ' + escapeHtml(s.device) + ' (' + escapeHtml(s.play_method || 'Direct') + ')</div></div>' +
            '<button class="cv-btn cv-btn-sm cv-btn-danger" data-jfstop="' + escapeHtml(s.id) + '">Stop</button></div>';
        }).join('');
        el.querySelectorAll('button[data-jfstop]').forEach(function (b) {
          b.addEventListener('click', async function () {
            try { var r = await apiPost('/ctrl/api/apps/jellyfin/stop', { session_id: b.getAttribute('data-jfstop') }); toast(r.message); renderAppsTab(body); }
            catch (err) { toast(err.message, true); }
          });
        });
      }
    } catch (err) { var el2 = document.getElementById('cv-jf-sessions'); if (el2) el2.innerHTML = '<div class="cv-row-sub">' + escapeHtml(err.message) + '</div>'; }
  }

  async function renderDrawerTab(tab) {
    stopDrawerPollers();
    var body = document.getElementById('cv-drawer-body');
    if (!body) return;
    body.innerHTML = '<div style="color:var(--cv-dim);font-size:13px">Loading…</div>';
    if (tab === 'appearance') return renderAppearanceTab(body);
    if (tab === 'services') return renderServicesTab(body);
    if (tab === 'public') return renderPublicTab(body);
    if (tab === 'stacks') return renderStacksTab(body);
    if (tab === 'qbit') return renderQBitTab(body, false);
    if (tab === 'seerr') return renderSeerrTab(body);
    if (tab === 'apps') return renderAppsTab(body);

    if (tab === 'containers') {
      try {
        var d = await apiGet('/ctrl/api/containers');
        var list = d.containers || [];
        window.__cvContainers = list;
        renderOnDemandBar(list);

        var stackCounts = Object.create(null);
        var hasStandalone = false;
        list.forEach(function (c) {
          if (c.project) stackCounts[c.project] = (stackCounts[c.project] || 0) + 1;
          else hasStandalone = true;
        });
        var stackNames = Object.keys(stackCounts).sort(function (a, b) {
          return a.toLowerCase().localeCompare(b.toLowerCase());
        });
        if (containersUIState.stack !== 'ALL' && containersUIState.stack !== '__standalone__' && !stackCounts[containersUIState.stack]) {
          containersUIState.stack = 'ALL';
        }

        body.innerHTML =
          '<div class="cv-search-row">' +
            '<input class="cv-input" id="cv-c-filter" value="' + escapeHtml(containersUIState.search) + '" placeholder="Filter ' + list.length + ' containers or stacks…" />' +
            '<select class="cv-select" id="cv-c-stack-filter" style="max-width:170px">' +
              '<option value="ALL">All Stacks (' + stackNames.length + ')</option>' +
              stackNames.map(function (st) {
                return '<option value="' + escapeHtml(st) + '"' + (containersUIState.stack === st ? ' selected' : '') + '>' + escapeHtml(st) + ' (' + stackCounts[st] + ')</option>';
              }).join('') +
              (hasStandalone ? '<option value="__standalone__"' + (containersUIState.stack === '__standalone__' ? ' selected' : '') + '>Standalone</option>' : '') +
            '</select>' +
          '</div>' +
          '<div id="cv-c-list"></div>';

        function draw() {
          var ql = (containersUIState.search || '').toLowerCase().trim();
          var sf = containersUIState.stack || 'ALL';
          var filtered = list.filter(function (c) {
            if (sf === '__standalone__' && c.project) return false;
            if (sf !== 'ALL' && sf !== '__standalone__' && c.project !== sf) return false;
            if (!ql) return true;
            return (c.name || '').toLowerCase().includes(ql) ||
              (c.label || '').toLowerCase().includes(ql) ||
              (c.state || '').toLowerCase().includes(ql) ||
              (c.project || '').toLowerCase().includes(ql) ||
              (c.service || '').toLowerCase().includes(ql) ||
              (c.stack_source || '').toLowerCase().includes(ql) ||
              (c.image || '').toLowerCase().includes(ql);
          });
          var listEl = document.getElementById('cv-c-list');
          if (!filtered.length) {
            listEl.innerHTML = '<div class="cv-row-sub" style="padding:8px 0">No matching containers.</div>';
            return;
          }
          listEl.innerHTML = filtered.map(function (c) {
            var up = c.state === 'running';
            var stackBadges = '';
            if (c.project) {
              var srcLbl = c.stack_source ? (' · ' + String(c.stack_source).toUpperCase()) : '';
              var svcTxt = (c.service && c.service !== c.name) ? (' <span class="cv-tag" title="Compose service name">svc: ' + escapeHtml(c.service) + '</span>') : '';
              stackBadges = '<div class="cv-card-badges">' +
                '<button type="button" class="cv-tag cv-tag-stack" data-open-stack="' + escapeHtml(c.project) + '" title="Open stack ' + escapeHtml(c.project) + ' in Stacks tab">📦 ' + escapeHtml(c.project) + escapeHtml(srcLbl) + '</button>' +
                svcTxt +
              '</div>';
            } else {
              stackBadges = '<div class="cv-card-badges"><span class="cv-tag">Standalone</span></div>';
            }
            return '<div class="cv-list-row"><div class="cv-row-meta"><div class="cv-row-title"><span class="cv-dot ' + (up ? 'up' : '') + '" style="margin-right:6px"></span>' + escapeHtml(c.label) + (c.protected ? ' <span class="cv-tag cv-tag-warn">CORE</span>' : '') + '</div>' +
              '<div class="cv-row-sub">' + escapeHtml(c.name) + ' · ' + escapeHtml(c.status) + '</div>' +
              stackBadges +
              '</div><div class="cv-row-btns">' +
              (up
                ? '<button class="cv-btn cv-btn-sm" data-ca="restart" data-cn="' + escapeHtml(c.name) + '" data-prot="' + c.protected + '">Restart</button>' +
                  '<button class="cv-btn cv-btn-sm cv-btn-danger" data-ca="stop" data-cn="' + escapeHtml(c.name) + '" data-prot="' + c.protected + '">Stop</button>'
                : '<button class="cv-btn cv-btn-sm cv-btn-primary" data-ca="start" data-cn="' + escapeHtml(c.name) + '" data-prot="false">Start</button>') +
              '</div></div>';
          }).join('');

          listEl.querySelectorAll('button[data-ca]').forEach(function (b) {
            b.addEventListener('click', async function () {
              var cn = b.getAttribute('data-cn'), ca = b.getAttribute('data-ca'), prot = b.getAttribute('data-prot') === 'true';
              if (prot && !confirm('Confirm ' + ca.toUpperCase() + ' on core container "' + cn + '"?')) return;
              b.disabled = true;
              try { var r = await apiPost('/ctrl/api/containers/' + encodeURIComponent(cn) + '/' + ca, {}); if (window.__cvClearDockerCache) window.__cvClearDockerCache(); toast(r.message); renderDrawerTab('containers'); }
              catch (err) { toast(err.message, true); b.disabled = false; }
            });
          });
          listEl.querySelectorAll('button[data-open-stack]').forEach(function (b) {
            b.addEventListener('click', function () {
              var stName = b.getAttribute('data-open-stack');
              stacksState.expanded[stName] = true;
              stacksState.source = 'all';
              stacksState.search = '';
              switchDrawerTab('stacks');
            });
          });
        }
        draw();
        document.getElementById('cv-c-filter').addEventListener('input', function (e) { containersUIState.search = e.target.value; draw(); });
        document.getElementById('cv-c-stack-filter').addEventListener('change', function (e) { containersUIState.stack = e.target.value; draw(); });
      } catch (err) { body.innerHTML = '<div style="color:var(--cv-red)">' + escapeHtml(err.message) + '</div>'; }
      return;
    }

    if (tab === 'security') {
      try {
        var st = await apiGet('/ctrl/api/auth/status');
        body.innerHTML =
          (st.using_initial_pass ? '<div class="cv-tcard cv-glass" style="border-color:var(--cv-amber);margin-bottom:10px"><div class="cv-row-title" style="color:var(--cv-amber)">Using Initial Generated Password</div><div class="cv-row-sub" style="white-space:normal">Change your password below to automatically remove /etc/casavault-home/initial-password.txt</div></div>' : '') +
          '<div class="cv-section-h">YubiKey Authenticator 2FA (TOTP)</div>' +
          '<div class="cv-qr-box">' +
            (st.totp_qr ? '<img src="' + st.totp_qr + '" alt="YubiKey TOTP QR" />' : '') +
            '<div style="flex:1;min-width:180px">' +
              '<div class="cv-row-title">Status: ' + (st.totp_enabled ? '<span class="cv-tag cv-tag-ok">REQUIRED ON LOGIN</span>' : '<span class="cv-tag">OPTIONAL / OFF</span>') + '</div>' +
              '<div class="cv-row-sub" style="margin:6px 0;white-space:normal;word-break:break-all">Secret: ' + escapeHtml(st.totp_secret) + '</div>' +
              '<div style="font-size:11.5px;color:var(--cv-dim)">Scan in Yubico Authenticator (OATH TOTP), then verify a 6-digit code to enable.</div>' +
            '</div></div>' +
          (st.totp_enabled
            ? '<div style="display:flex;gap:8px;margin-bottom:16px"><button class="cv-btn cv-btn-danger" id="cv-totp-disable">Disable YubiKey 2FA</button><button class="cv-btn" id="cv-totp-rotate">Rotate Secret</button></div>'
            : '<div style="display:flex;gap:8px;margin-bottom:16px"><input class="cv-input" id="cv-totp-code" style="margin:0;flex:1" placeholder="Enter 6-digit code to verify & enable" maxlength="7" /><button class="cv-btn cv-btn-primary" id="cv-totp-enable">Enable 2FA</button></div>') +
          '<div class="cv-section-h">Change Admin Password</div>' +
          '<form id="cv-pw-form"><input class="cv-input" id="cv-pw-cur" type="password" placeholder="Current password" required /><input class="cv-input" id="cv-pw-new" type="password" placeholder="New password (min 8 chars)" minlength="8" required /><button type="submit" class="cv-btn cv-btn-primary">Update Password</button></form>';

        var enBtn = document.getElementById('cv-totp-enable');
        if (enBtn) enBtn.addEventListener('click', async function () {
          try { var r = await apiPost('/ctrl/api/auth/totp', { action: 'enable', code: document.getElementById('cv-totp-code').value }); toast(r.message); renderDrawerTab('security'); }
          catch (err) { toast(err.message, true); }
        });
        var disBtn = document.getElementById('cv-totp-disable');
        if (disBtn) disBtn.addEventListener('click', async function () {
          if (!confirm('Disable YubiKey 2FA?')) return;
          try { var r = await apiPost('/ctrl/api/auth/totp', { action: 'disable' }); toast(r.message); renderDrawerTab('security'); }
          catch (err) { toast(err.message, true); }
        });
        var rotBtn = document.getElementById('cv-totp-rotate');
        if (rotBtn) rotBtn.addEventListener('click', async function () {
          if (!confirm('Generate a brand-new TOTP secret?')) return;
          try { var r = await apiPost('/ctrl/api/auth/totp', { action: 'rotate' }); toast(r.message); renderDrawerTab('security'); }
          catch (err) { toast(err.message, true); }
        });
        document.getElementById('cv-pw-form').addEventListener('submit', async function (e) {
          e.preventDefault();
          try { var r = await apiPost('/ctrl/api/auth/password', { current: document.getElementById('cv-pw-cur').value, new: document.getElementById('cv-pw-new').value }); toast(r.message); renderDrawerTab('security'); }
          catch (err) { toast(err.message, true); }
        });
      } catch (err) { body.innerHTML = '<div style="color:var(--cv-red)">' + escapeHtml(err.message) + '</div>'; }
    }
  }

  function escapeHtml(s) {
    return String(s == null ? '' : s)
      .replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;').replace(/'/g, '&#39;');
  }

  // ===== 9B. PUBLIC PANEL PUBLISHING, PER-SERVICE PRESETS & RIGHT-CLICK CONTEXT MENU =====
  var publicCatalog = null;
  var publicCatalogPromise = null;
  var suppressNextCardClickUntil = 0;

  function syncAdminDualUrlsFromCatalog(cat) {
    if (!cat || !Array.isArray(cat.dual_urls)) return;
    replaceDualUrlMap(cat.dual_urls);
  }

  async function loadPublicCatalog(force) {
    if (publicCatalog && !force) return publicCatalog;
    if (publicCatalogPromise && !force) return publicCatalogPromise;
    publicCatalogPromise = apiGet('/ctrl/api/public/catalog')
      .then(function (cat) {
        publicCatalog = cat;
        syncAdminDualUrlsFromCatalog(cat);
        return cat;
      })
      .catch(function () { return publicCatalog; })
      .finally(function () { publicCatalogPromise = null; });
    return publicCatalogPromise;
  }

  function findCatalogItem(name) {
    if (!publicCatalog || !Array.isArray(publicCatalog.services)) return null;
    var target = String(name || '').trim().toLowerCase();
    for (var i = 0; i < publicCatalog.services.length; i++) {
      if (String(publicCatalog.services[i].name || '').trim().toLowerCase() === target) {
        return publicCatalog.services[i];
      }
    }
    return null;
  }

  function extractServiceFromCard(card) {
    var li = card.closest('li.service');
    var name = li ? (li.getAttribute('data-name') || '').trim() : '';
    if (!name) {
      var nameEl = card.querySelector('.service-name');
      if (nameEl) {
        var clone = nameEl.cloneNode(true);
        clone.querySelectorAll('.service-description, .cv-lan-badge').forEach(function (x) { x.remove(); });
        name = (clone.textContent || '').trim();
      }
    }
    var a = card.querySelector('a[href]');
    var origHref = a ? (a.getAttribute('data-cv-orig-href') || a.getAttribute('href') || '') : '';
    var liveHref = a ? (a.getAttribute('href') || origHref) : '';
    var descEl = card.querySelector('.service-description');
    var desc = descEl ? (descEl.textContent || '').trim() : '';
    return { name: name, origHref: origHref, liveHref: liveHref, desc: desc };
  }

  function shortHost(u) {
    try { return new URL(u).host; } catch (_) { return u || ''; }
  }

  function copyToClipboard(text) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      return navigator.clipboard.writeText(text).catch(function () { fallbackCopy(text); });
    }
    fallbackCopy(text);
    return Promise.resolve();
  }
  function fallbackCopy(text) {
    var ta = document.createElement('textarea');
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    try { document.execCommand('copy'); } catch (_) {}
    ta.remove();
  }

  function closeContextMenu() {
    var menu = document.getElementById('cv-ctx-menu');
    if (menu) menu.classList.remove('open');
  }

  function refreshPublicTabIfOpen() {
    var dr = document.getElementById('cv-drawer');
    if (dr && dr.classList.contains('open') && currentTab === 'public') {
      renderDrawerTab('public');
    }
  }

  async function quickPublishService(name) {
    var res = await apiPost('/ctrl/api/public/publish', { name: name, use_preset: true });
    if (res.catalog) {
      publicCatalog = res.catalog;
      syncAdminDualUrlsFromCatalog(res.catalog);
    }
    toast(res.message || ('Added ' + name + ' to Public Panel'));
    refreshPublicTabIfOpen();
    return res;
  }

  async function quickRemoveService(name) {
    var res = await apiPost('/ctrl/api/public/remove', { name: name });
    if (res.catalog) {
      publicCatalog = res.catalog;
      syncAdminDualUrlsFromCatalog(res.catalog);
    }
    toast(res.message || ('Removed ' + name + ' from Public Panel'));
    refreshPublicTabIfOpen();
    return res;
  }

  async function openServiceContextMenu(card, x, y) {
    var info = extractServiceFromCard(card);
    if (!info.name) return;
    if (!publicCatalog) await loadPublicCatalog(true);

    var menu = document.getElementById('cv-ctx-menu');
    if (!menu) return;

    var item = findCatalogItem(info.name);
    var onPublic = !!(item && item.on_public);
    var preset = item ? (onPublic && item.current_public ? item.current_public : item.preset) : {
      name: info.name,
      public_group: 'Services',
      local_url: info.origHref,
      remote_url: '',
      description: info.desc,
      enable_monitor: true,
      site_monitor: info.origHref
    };
    var pubHref = IS_LOCAL ? ('http://' + HOST + ':3005') : PUBLIC_REMOTE_URL;
    var openUrl = IS_LOCAL ? (preset.local_url || info.liveHref || preset.remote_url) : (preset.remote_url || info.liveHref || preset.local_url);
    var routeSummary = preset.remote_url ? shortHost(preset.remote_url) : (preset.local_url ? shortHost(preset.local_url) + ' (LAN)' : 'Internal · No Web UI');

    menu.innerHTML =
      '<div class="cv-ctx-head">' +
        '<div class="cv-ctx-title-row">' +
          '<span class="cv-ctx-name">' + escapeHtml(info.name) + '</span>' +
          (onPublic
            ? '<span class="cv-tag cv-tag-ok">ON PUBLIC</span>'
            : '<span class="cv-tag">ADMIN ONLY</span>') +
        '</div>' +
        '<div class="cv-ctx-meta">' + escapeHtml(preset.public_group || 'Services') + ' · ' + escapeHtml(routeSummary) + '</div>' +
      '</div>' +
      (onPublic
        ? '<button type="button" class="cv-ctx-item cv-ctx-item-primary" data-ctx="edit">' +
            '<span>✏️ Edit Public Preset…</span>' +
            '<span class="cv-ctx-sub">Section, Local/HTTPS URLs & status dot</span>' +
          '</button>' +
          '<button type="button" class="cv-ctx-item cv-ctx-item-danger" data-ctx="remove">' +
            '<span>🗑 Remove from Public Panel</span>' +
            '<span class="cv-ctx-sub">Hides from Public (keeps saved preset)</span>' +
          '</button>'
        : ((preset.local_url || preset.remote_url)
            ? '<button type="button" class="cv-ctx-item cv-ctx-item-primary" data-ctx="publish">' +
                '<span>🌐 Add to Public Panel</span>' +
                '<span class="cv-ctx-sub">Preset → ' + escapeHtml(preset.public_group || 'Services') + ' (no CPU/MEM/widgets)</span>' +
              '</button>'
            : '') +
          '<button type="button" class="cv-ctx-item" data-ctx="edit">' +
            '<span>⚙️ Configure Public Preset…</span>' +
            '<span class="cv-ctx-sub">Edit section, LAN/HTTPS URL & description</span>' +
          '</button>') +
      '<div class="cv-ctx-sep"></div>' +
      '<button type="button" class="cv-ctx-item" data-ctx="edit-admin">' +
        '<span>🛠 Edit Admin Service…</span>' +
        '<span class="cv-ctx-sub">URLs, section, icon, Docker monitor or widget</span>' +
      '</button>' +
      (openUrl ? '<button type="button" class="cv-ctx-item" data-ctx="open"><span>↗ Open ' + escapeHtml(info.name) + '</span><span class="cv-ctx-sub">' + escapeHtml(openUrl) + '</span></button>' : '') +
      (onPublic ? '<button type="button" class="cv-ctx-item" data-ctx="open-public"><span>🌐 Open Public Panel</span></button>' : '') +
      (openUrl ? '<button type="button" class="cv-ctx-item" data-ctx="copy"><span>📋 Copy URL</span></button>' : '');

    // Measure and flip cleanly above/left of cursor if near viewport edges
    menu.style.visibility = 'hidden';
    menu.style.left = '0px';
    menu.style.top = '0px';
    menu.classList.add('open');
    function placeMenu() {
      var rect = menu.getBoundingClientRect();
      var vw = document.documentElement.clientWidth || window.innerWidth;
      var vh = document.documentElement.clientHeight || window.innerHeight;
      var mw = rect.width || 290;
      var mh = rect.height || 240;
      var left = (x + mw + 12 <= vw) ? x : Math.max(10, Math.min(x - mw, vw - mw - 12));
      var top = (y + mh + 12 <= vh) ? y : Math.max(10, Math.min(y - mh, vh - mh - 12));
      menu.style.left = Math.round(left) + 'px';
      menu.style.top = Math.round(top) + 'px';
      menu.style.visibility = 'visible';
    }
    placeMenu();
    requestAnimationFrame(placeMenu);

    menu.querySelectorAll('[data-ctx]').forEach(function (btn) {
      btn.addEventListener('click', async function () {
        var act = btn.getAttribute('data-ctx');
        if (act === 'open') { closeContextMenu(); window.open(openUrl, '_blank', 'noopener'); return; }
        if (act === 'open-public') { closeContextMenu(); window.open(pubHref, '_blank', 'noopener'); return; }
        if (act === 'copy') { closeContextMenu(); await copyToClipboard(openUrl); toast('Copied: ' + openUrl); return; }
        if (act === 'edit') { closeContextMenu(); openPresetModal(info.name, info); return; }
        if (act === 'edit-admin') { closeContextMenu(); openAdminServiceModal({ name: info.name, fallback: info }); return; }
        if (act === 'publish') {
          btn.disabled = true;
          try { await quickPublishService(info.name); }
          catch (err) { toast(err.message, true); }
          closeContextMenu();
          return;
        }
        if (act === 'remove') {
          btn.disabled = true;
          try { await quickRemoveService(info.name); }
          catch (err) { toast(err.message, true); }
          closeContextMenu();
        }
      });
    });
  }

  function closePresetModal() {
    var bd = document.getElementById('cv-preset-modal-backdrop');
    var modal = document.getElementById('cv-preset-modal');
    if (modal) modal.classList.remove('cv-modal-wide');
    if (bd) bd.classList.remove('open');
  }

  async function openPresetModal(serviceName, fallbackInfo) {
    if (!publicCatalog) await loadPublicCatalog(true);
    var bd = document.getElementById('cv-preset-modal-backdrop');
    var modal = document.getElementById('cv-preset-modal');
    if (!bd || !modal) return;

    var item = findCatalogItem(serviceName);
    var onPublic = !!(item && item.on_public);
    var p = item
      ? JSON.parse(JSON.stringify(onPublic && item.current_public ? item.current_public : item.preset))
      : {
          name: serviceName,
          public_group: 'Services',
          icon: '',
          local_url: (fallbackInfo && fallbackInfo.origHref) || '',
          remote_url: '',
          description: (fallbackInfo && fallbackInfo.desc) || '',
          site_monitor: (fallbackInfo && fallbackInfo.origHref) || '',
          enable_monitor: !!(fallbackInfo && fallbackInfo.origHref)
        };

    var groupSet = {};
    var groupList = [];
    function addGrp(g) {
      var trimmed = String(g || '').trim();
      if (!trimmed) return;
      var k = trimmed.toLowerCase();
      if (!groupSet[k]) { groupSet[k] = true; groupList.push(trimmed); }
    }
    ((publicCatalog && publicCatalog.public_groups) || []).forEach(addGrp);
    [p.public_group, 'Media & Reading', 'Photos, Files & Search', 'Utilities (On-Demand)', 'Downloads & Arr Stack', 'Host, Cloud & Network'].forEach(addGrp);

    modal.innerHTML =
      '<div class="cv-modal-head">' +
        '<div class="cv-modal-title">' +
          '<span>PUBLIC PRESET // ' + escapeHtml(p.name) + '</span>' +
          (onPublic ? '<span class="cv-tag cv-tag-ok">ON PUBLIC</span>' : '<span class="cv-tag">ADMIN ONLY</span>') +
        '</div>' +
        '<button type="button" class="cv-btn cv-btn-sm" id="cv-pm-close">✕</button>' +
      '</div>' +
      '<div class="cv-modal-body">' +
        '<div class="cv-safe-banner">🔒 <strong>Zero Admin Insights:</strong> Only the service icon, link, description &amp; optional online dot are published. Docker CPU / MEM / RX / TX stats, container info &amp; API widgets are automatically stripped.</div>' +
        '<label class="cv-field-label" for="cv-pm-group">Public Section</label>' +
        '<select class="cv-select" id="cv-pm-group">' +
          groupList.map(function (g) {
            return '<option value="' + escapeHtml(g) + '"' + (g.toLowerCase() === String(p.public_group || '').toLowerCase() ? ' selected' : '') + '>' + escapeHtml(g) + '</option>';
          }).join('') +
          '<option value="__custom__">+ New custom section…</option>' +
        '</select>' +
        '<input class="cv-input" id="cv-pm-group-custom" style="display:none" placeholder="Enter new Public section name…" maxlength="80" />' +
        '<label class="cv-field-label" for="cv-pm-local">Local URL (LAN Direct · 192.168.1.x)</label>' +
        '<input class="cv-input" id="cv-pm-local" value="' + escapeHtml(p.local_url || '') + '" placeholder="http://192.168.1.100:2283" />' +
        '<label class="cv-field-label" for="cv-pm-remote">Remote HTTPS URL (Reverse Proxy · *.homelab.example.com)</label>' +
        '<input class="cv-input" id="cv-pm-remote" value="' + escapeHtml(p.remote_url || '') + '" placeholder="https://service.homelab.example.com (optional)" />' +
        '<label class="cv-field-label" for="cv-pm-desc">Public Description</label>' +
        '<input class="cv-input" id="cv-pm-desc" value="' + escapeHtml(p.description || '') + '" placeholder="Short visitor-friendly description" maxlength="180" />' +
        '<label class="cv-field-label" for="cv-pm-icon">Icon</label>' +
        '<input class="cv-input" id="cv-pm-icon" value="' + escapeHtml(p.icon || '') + '" placeholder="sh-immich or mdi-folder-network" maxlength="180" />' +
        '<label class="cv-check-row"><input type="checkbox" id="cv-pm-mon-en"' + (p.enable_monitor ? ' checked' : '') + ' /> Show online/offline status dot (lightweight HTTP check only)</label>' +
        '<div id="cv-pm-mon-wrap" style="display:' + (p.enable_monitor ? 'block' : 'none') + '">' +
          '<label class="cv-field-label" for="cv-pm-mon-url">Status Monitor URL</label>' +
          '<input class="cv-input" id="cv-pm-mon-url" value="' + escapeHtml(p.site_monitor || p.local_url || '') + '" placeholder="http://192.168.1.100:2283/api/server/ping" />' +
        '</div>' +
      '</div>' +
      '<div class="cv-modal-foot">' +
        (onPublic
          ? '<button type="button" class="cv-btn cv-btn-danger" id="cv-pm-remove">🗑 Remove from Public</button>' +
            '<div style="display:flex;gap:8px;margin-left:auto"><button type="button" class="cv-btn" id="cv-pm-cancel">Cancel</button><button type="button" class="cv-btn cv-btn-primary" id="cv-pm-publish">💾 Save &amp; Update Public</button></div>'
          : '<button type="button" class="cv-btn" id="cv-pm-save">Save Preset Only</button>' +
            '<div style="display:flex;gap:8px;margin-left:auto"><button type="button" class="cv-btn" id="cv-pm-cancel">Cancel</button><button type="button" class="cv-btn cv-btn-primary" id="cv-pm-publish">🌐 Add to Public Panel</button></div>') +
      '</div>';

    bd.classList.add('open');

    var grpSel = document.getElementById('cv-pm-group');
    var grpCus = document.getElementById('cv-pm-group-custom');
    grpSel.addEventListener('change', function () {
      var isC = grpSel.value === '__custom__';
      grpCus.style.display = isC ? 'block' : 'none';
      if (isC) grpCus.focus();
    });

    var monEn = document.getElementById('cv-pm-mon-en');
    var monWrap = document.getElementById('cv-pm-mon-wrap');
    monEn.addEventListener('change', function () {
      monWrap.style.display = monEn.checked ? 'block' : 'none';
    });

    function collectForm() {
      var groupVal = grpSel.value === '__custom__' ? grpCus.value.trim() : grpSel.value;
      var locVal = document.getElementById('cv-pm-local').value.trim();
      var remVal = document.getElementById('cv-pm-remote').value.trim();
      var monUrl = document.getElementById('cv-pm-mon-url').value.trim();
      return {
        name: p.name,
        public_group: groupVal || 'Services',
        icon: document.getElementById('cv-pm-icon').value.trim(),
        local_url: locVal,
        remote_url: remVal,
        description: document.getElementById('cv-pm-desc').value.trim(),
        enable_monitor: monEn.checked,
        site_monitor: monEn.checked ? (monUrl || locVal || remVal) : ''
      };
    }

    document.getElementById('cv-pm-close').addEventListener('click', closePresetModal);
    document.getElementById('cv-pm-cancel').addEventListener('click', closePresetModal);

    var pubBtn = document.getElementById('cv-pm-publish');
    pubBtn.addEventListener('click', async function () {
      pubBtn.disabled = true;
      try {
        var payload = collectForm();
        payload.use_preset = false;
        var res = await apiPost('/ctrl/api/public/publish', payload);
        if (res.catalog) {
          publicCatalog = res.catalog;
          syncAdminDualUrlsFromCatalog(res.catalog);
        }
        toast(res.message || ('Published ' + p.name));
        closePresetModal();
        refreshPublicTabIfOpen();
      } catch (err) {
        toast(err.message, true);
        pubBtn.disabled = false;
      }
    });

    var saveBtn = document.getElementById('cv-pm-save');
    if (saveBtn) {
      saveBtn.addEventListener('click', async function () {
        saveBtn.disabled = true;
        try {
          var payload = collectForm();
          payload.also_update_live = false;
          var res = await apiPost('/ctrl/api/public/preset', payload);
          if (res.catalog) {
            publicCatalog = res.catalog;
            syncAdminDualUrlsFromCatalog(res.catalog);
          }
          toast(res.message || ('Saved preset for ' + p.name));
          closePresetModal();
          refreshPublicTabIfOpen();
        } catch (err) {
          toast(err.message, true);
          saveBtn.disabled = false;
        }
      });
    }

    var remBtn = document.getElementById('cv-pm-remove');
    if (remBtn) {
      remBtn.addEventListener('click', async function () {
        remBtn.disabled = true;
        try {
          await quickRemoveService(p.name);
          closePresetModal();
        } catch (err) {
          toast(err.message, true);
          remBtn.disabled = false;
        }
      });
    }
  }

  async function renderPublicTab(body) {
    try {
      var cat = await loadPublicCatalog(true);
      var services = (cat && cat.services) || [];
      var pubHref = IS_LOCAL ? ('http://' + HOST + ':3005') : PUBLIC_REMOTE_URL;
      var pubCount = services.filter(function (s) { return s.on_public; }).length;

      body.innerHTML =
        '<div class="cv-slot-banner">' +
          '<div><strong>' + pubCount + ' service' + (pubCount === 1 ? '' : 's') + ' on Public Panel</strong><div style="font-size:11px;color:var(--cv-dim);margin-top:2px">Tip: Right-click (or long-press on tablet) any service card on the dashboard for instant Public actions.</div></div>' +
          '<a class="cv-btn cv-btn-sm cv-btn-primary" href="' + pubHref + '" target="_blank" rel="noopener">↗ Open Public</a>' +
        '</div>' +
        '<input class="cv-input" id="cv-pub-filter" placeholder="Filter services or sections…" />' +
        '<div id="cv-pub-mgr-list"></div>';

      function draw(q) {
        var ql = String(q || '').toLowerCase().trim();
        var filtered = services.filter(function (s) {
          if (!ql) return true;
          return (s.name || '').toLowerCase().includes(ql) ||
            (s.public_group || '').toLowerCase().includes(ql) ||
            (s.admin_group || '').toLowerCase().includes(ql) ||
            ((s.preset && s.preset.remote_url) || '').toLowerCase().includes(ql);
        });
        var onPub = filtered.filter(function (s) { return s.on_public; });
        var avail = filtered.filter(function (s) { return !s.on_public; });

        var html = '<div class="cv-section-h">Published on Public Panel (' + onPub.length + ')</div>';
        if (!onPub.length) {
          html += '<div class="cv-row-sub" style="padding:4px 0 8px">No matching services currently on Public.</div>';
        } else {
          html += onPub.map(function (s) {
            var p = s.current_public || s.preset || {};
            var route = p.remote_url ? shortHost(p.remote_url) : shortHost(p.local_url || '');
            return '<div class="cv-list-row">' +
              '<div class="cv-row-meta">' +
                '<div class="cv-row-title"><span class="cv-dot up" style="margin-right:6px"></span>' + escapeHtml(s.name) + '</div>' +
                '<div class="cv-row-sub">' + escapeHtml(s.public_group || p.public_group || '') + ' · ' + escapeHtml(route) + '</div>' +
              '</div>' +
              '<div class="cv-row-btns">' +
                '<button type="button" class="cv-btn cv-btn-sm" data-pm-edit="' + escapeHtml(s.name) + '">Edit</button>' +
                '<button type="button" class="cv-btn cv-btn-sm cv-btn-danger" data-pm-rm="' + escapeHtml(s.name) + '">Remove</button>' +
              '</div></div>';
          }).join('');
        }

        html += '<div class="cv-section-h">Available Services &amp; Presets (' + avail.length + ')</div>';
        if (!avail.length) {
          html += '<div class="cv-row-sub" style="padding:4px 0">All matching services are already on Public.</div>';
        } else {
          html += avail.map(function (s) {
            var p = s.preset || {};
            var hasUrl = !!(p.remote_url || p.local_url);
            var route = p.remote_url ? shortHost(p.remote_url) : (p.local_url ? shortHost(p.local_url) + ' (LAN)' : 'Internal · No Web UI');
            return '<div class="cv-list-row">' +
              '<div class="cv-row-meta">' +
                '<div class="cv-row-title">' + escapeHtml(s.name) + (s.has_custom ? ' <span class="cv-tag cv-tag-sleep">CUSTOM PRESET</span>' : '') + '</div>' +
                '<div class="cv-row-sub">Preset: ' + escapeHtml(p.public_group || '') + ' · ' + escapeHtml(route) + '</div>' +
              '</div>' +
              '<div class="cv-row-btns">' +
                '<button type="button" class="cv-btn cv-btn-sm" data-pm-edit="' + escapeHtml(s.name) + '">⚙ Preset</button>' +
                (hasUrl ? '<button type="button" class="cv-btn cv-btn-sm cv-btn-primary" data-pm-add="' + escapeHtml(s.name) + '">+ Add</button>' : '') +
              '</div></div>';
          }).join('');
        }

        var listEl = document.getElementById('cv-pub-mgr-list');
        listEl.innerHTML = html;
        listEl.querySelectorAll('[data-pm-edit]').forEach(function (b) {
          b.addEventListener('click', function () { openPresetModal(b.getAttribute('data-pm-edit')); });
        });
        listEl.querySelectorAll('[data-pm-add]').forEach(function (b) {
          b.addEventListener('click', async function () {
            b.disabled = true; b.textContent = '…';
            try { await quickPublishService(b.getAttribute('data-pm-add')); }
            catch (err) { toast(err.message, true); b.disabled = false; b.textContent = '+ Add'; }
          });
        });
        listEl.querySelectorAll('[data-pm-rm]').forEach(function (b) {
          b.addEventListener('click', async function () {
            b.disabled = true; b.textContent = '…';
            try { await quickRemoveService(b.getAttribute('data-pm-rm')); }
            catch (err) { toast(err.message, true); b.disabled = false; b.textContent = 'Remove'; }
          });
        });
      }

      draw('');
      document.getElementById('cv-pub-filter').addEventListener('input', function (e) { draw(e.target.value); });
    } catch (err) {
      body.innerHTML = '<div style="color:var(--cv-red)">' + escapeHtml(err.message) + '</div>';
    }
  }

  function initServiceContextMenu() {
    // Desktop right-click on any service card
    document.addEventListener('contextmenu', function (e) {
      var card = e.target && e.target.closest ? e.target.closest('.service-card') : null;
      if (!card) { closeContextMenu(); return; }
      if (card.closest('#cv-topbar-wrap') || card.closest('#cv-specs-pane') || card.closest('#cv-drawer') || card.closest('#cv-preset-modal-backdrop')) return;
      e.preventDefault();
      e.stopPropagation();
      openServiceContextMenu(card, e.clientX, e.clientY);
    }, true);

    // Touch long-press (~550ms) for tablets (Samsung Galaxy Tab S9) without interfering with taps or scrolling
    var lpTimer = null, lpStartX = 0, lpStartY = 0;
    function clearLP() { if (lpTimer) { clearTimeout(lpTimer); lpTimer = null; } }
    document.addEventListener('touchstart', function (e) {
      if (!e.touches || e.touches.length !== 1) return;
      var card = e.target && e.target.closest ? e.target.closest('.service-card') : null;
      if (!card) return;
      if (card.closest('#cv-topbar-wrap') || card.closest('#cv-specs-pane') || card.closest('#cv-drawer') || card.closest('#cv-preset-modal-backdrop')) return;
      var t = e.touches[0];
      lpStartX = t.clientX; lpStartY = t.clientY;
      clearLP();
      lpTimer = setTimeout(function () {
        lpTimer = null;
        suppressNextCardClickUntil = Date.now() + 700;
        openServiceContextMenu(card, lpStartX, lpStartY);
      }, 550);
    }, { passive: true });
    document.addEventListener('touchmove', function (e) {
      if (!lpTimer || !e.touches || !e.touches.length) return;
      var t = e.touches[0];
      if (Math.hypot(t.clientX - lpStartX, t.clientY - lpStartY) > 10) clearLP();
    }, { passive: true });
    document.addEventListener('touchend', clearLP, { passive: true });
    document.addEventListener('touchcancel', clearLP, { passive: true });

    document.addEventListener('click', function (e) {
      if (Date.now() < suppressNextCardClickUntil) {
        e.preventDefault();
        e.stopPropagation();
        return;
      }
      var menu = document.getElementById('cv-ctx-menu');
      if (menu && menu.classList.contains('open') && !menu.contains(e.target)) {
        closeContextMenu();
      }
    }, true);

    document.addEventListener('keydown', function (e) {
      if (e.key === 'Escape') {
        closeContextMenu();
        closePresetModal();
      }
    });
    window.addEventListener('scroll', closeContextMenu, { passive: true });
    window.addEventListener('resize', closeContextMenu, { passive: true });
  }

  // ===== 9C. ADMIN DASHBOARD SERVICES MANAGER (ADD / EDIT / REMOVE + AUTO-DISCOVERY) =====
  var adminServicesState = null;
  var servicesBoardDirty = false;
  var svcFilterQuery = '';
  var svcFilterGroup = 'ALL';

  async function loadAdminServices(force) {
    if (adminServicesState && !force) return adminServicesState;
    var st = await apiGet('/ctrl/api/services');
    adminServicesState = st;
    if (st && Array.isArray(st.dual_urls) && st.dual_urls.length) {
      replaceDualUrlMap(st.dual_urls);
    }
    return st;
  }

  async function renderServicesTab(body) {
    try {
      var st = await loadAdminServices(true);
      var services = (st && st.services) || [];
      var groups = (st && st.groups) || [];
      var containers = (st && st.containers) || [];
      var unadded = containers.filter(function (c) {
        return !c.already_on_dashboard && c.name !== 'homepage-admin' && c.name !== 'homepage-public';
      });

      var html =
        '<div class="cv-slot-banner">' +
          '<div><strong>' + services.length + ' Admin service' + (services.length === 1 ? '' : 's') + '</strong>' +
          '<div style="font-size:11px;color:var(--cv-dim);margin-top:2px">' + unadded.length + ' unadded Docker container' + (unadded.length === 1 ? '' : 's') + ' detected · zero labels required</div></div>' +
          '<div style="display:flex;gap:6px;flex-wrap:wrap">' +
            '<button type="button" class="cv-btn cv-btn-sm' + (servicesBoardDirty ? ' cv-btn-primary' : '') + '" id="cv-svc-reload">↻ Reload</button>' +
            '<button type="button" class="cv-btn cv-btn-sm cv-btn-primary" id="cv-svc-add">＋ Add Service</button>' +
          '</div>' +
        '</div>' +
        (servicesBoardDirty
          ? '<div class="cv-warn-banner" style="display:flex;align-items:center;justify-content:space-between;gap:8px">' +
              '<span>Dashboard config updated on disk — reload page to see new/edited cards.</span>' +
              '<button type="button" class="cv-btn cv-btn-sm cv-btn-primary" id="cv-svc-reload-now">↻ Reload Now</button>' +
            '</div>'
          : '');

      if (unadded.length) {
        html += '<div class="cv-section-h">Detected Containers Not on Dashboard (' + unadded.length + ')</div>' +
          '<div class="cv-disc-grid">' +
          unadded.map(function (c) {
            var isUp = c.state === 'running';
            var sub = c.suggested_port ? (':' + c.suggested_port + ' · ' + c.state) : (c.state + ' · no mapped port');
            return '<div class="cv-disc-chip">' +
              '<div class="cv-disc-meta">' +
                '<div class="cv-disc-name"><span class="cv-dot ' + (isUp ? 'up' : 'stop') + '"></span>' + escapeHtml(c.suggested_name || c.name) + '</div>' +
                '<div class="cv-disc-sub" title="' + escapeHtml(c.name) + '">' + escapeHtml(c.name) + ' · ' + escapeHtml(sub) + '</div>' +
              '</div>' +
              '<button type="button" class="cv-btn cv-btn-sm cv-btn-primary" data-add-cnt="' + escapeHtml(c.name) + '">+ Add</button>' +
            '</div>';
          }).join('') +
          '</div>';
      }

      html +=
        '<div class="cv-search-row">' +
          '<input class="cv-input" id="cv-svc-search" value="' + escapeHtml(svcFilterQuery) + '" placeholder="Filter by name, URL, container or section…" />' +
          '<select class="cv-select" id="cv-svc-grp" style="max-width:170px">' +
            '<option value="ALL">All sections (' + groups.length + ')</option>' +
            groups.map(function (g) {
              return '<option value="' + escapeHtml(g.name) + '"' + (svcFilterGroup === g.name ? ' selected' : '') + '>' + escapeHtml(g.name) + ' (' + g.service_count + ')</option>';
            }).join('') +
          '</select>' +
        '</div>' +
        '<div id="cv-svc-list"></div>';

      body.innerHTML = html;

      document.getElementById('cv-svc-add').addEventListener('click', function () {
        openAdminServiceModal({});
      });
      document.getElementById('cv-svc-reload').addEventListener('click', function () {
        window.location.reload();
      });
      var rNow = document.getElementById('cv-svc-reload-now');
      if (rNow) rNow.addEventListener('click', function () { window.location.reload(); });

      body.querySelectorAll('[data-add-cnt]').forEach(function (b) {
        b.addEventListener('click', function () {
          openAdminServiceModal({ presetContainer: b.getAttribute('data-add-cnt') });
        });
      });

      function drawList() {
        var listEl = document.getElementById('cv-svc-list');
        if (!listEl) return;
        var q = svcFilterQuery.trim().toLowerCase();
        var filtered = services.filter(function (s) {
          if (svcFilterGroup !== 'ALL' && s.group !== svcFilterGroup) return false;
          if (!q) return true;
          return (s.name || '').toLowerCase().includes(q) ||
            (s.group || '').toLowerCase().includes(q) ||
            (s.href || '').toLowerCase().includes(q) ||
            (s.remote_url || '').toLowerCase().includes(q) ||
            (s.container || '').toLowerCase().includes(q) ||
            (s.description || '').toLowerCase().includes(q);
        });
        if (!filtered.length) {
          listEl.innerHTML = '<div class="cv-row-sub" style="padding:8px 0">No matching services.</div>';
          return;
        }
        var grouped = [];
        var grpMap = Object.create(null);
        filtered.forEach(function (s) {
          if (!grpMap[s.group]) {
            var gMeta = groups.find(function (g) { return g.name === s.group; });
            grpMap[s.group] = { name: s.group, cols: gMeta ? gMeta.columns : 4, items: [] };
            grouped.push(grpMap[s.group]);
          }
          grpMap[s.group].items.push(s);
        });

        listEl.innerHTML = grouped.map(function (grp) {
          return '<div class="cv-svc-group-hdr"><span>' + escapeHtml(grp.name) + ' (' + grp.items.length + ')</span><span>' + grp.cols + ' COLS</span></div>' +
            grp.items.map(function (s) {
              var monTag = '';
              if (s.monitor_kind === 'docker') {
                var up = s.container_state === 'running';
                monTag = '<span class="cv-tag ' + (up ? 'cv-tag-ok' : 'cv-tag-sleep') + '">🐳 ' + escapeHtml(s.container || '') + (s.container_state ? ' · ' + escapeHtml(s.container_state.toUpperCase()) : '') + '</span>';
              } else if (s.monitor_kind === 'siteMonitor') {
                monTag = '<span class="cv-tag">🌐 HTTP DOT</span>';
              } else if (s.monitor_kind === 'ping') {
                monTag = '<span class="cv-tag">📡 PING</span>';
              }
              return '<div class="cv-list-row">' +
                '<div class="cv-row-meta">' +
                  '<div class="cv-row-title">' + escapeHtml(s.name) + '</div>' +
                  '<div class="cv-row-sub">' + (s.href ? (escapeHtml(shortHost(s.href)) + (s.remote_url ? ' ↔ ' + escapeHtml(shortHost(s.remote_url)) : '')) : 'Internal · No Web UI') + '</div>' +
                  '<div class="cv-card-badges">' +
                    monTag +
                    (s.has_widget ? '<span class="cv-tag cv-tag-sleep">WIDGET</span>' : '') +
                    (s.on_public ? '<span class="cv-tag cv-tag-ok">ON PUBLIC</span>' : '') +
                  '</div>' +
                '</div>' +
                '<div class="cv-row-btns">' +
                  '<button type="button" class="cv-btn cv-btn-sm" data-svc-edit="' + escapeHtml(s.name) + '">Edit</button>' +
                  '<button type="button" class="cv-btn cv-btn-sm cv-btn-danger" data-svc-del="' + escapeHtml(s.name) + '">Delete</button>' +
                '</div>' +
              '</div>';
            }).join('');
        }).join('');

        listEl.querySelectorAll('[data-svc-edit]').forEach(function (b) {
          b.addEventListener('click', function () {
            openAdminServiceModal({ name: b.getAttribute('data-svc-edit') });
          });
        });
        listEl.querySelectorAll('[data-svc-del]').forEach(function (b) {
          b.addEventListener('click', async function () {
            var sName = b.getAttribute('data-svc-del');
            var sObj = services.find(function (x) { return x.name === sName; });
            var alsoPub = false;
            if (!confirm('Remove "' + sName + '" from Admin Dashboard?')) return;
            if (sObj && sObj.on_public) {
              alsoPub = confirm('"' + sName + '" is also published on the Public Panel. Remove it from the Public Panel too?');
            }
            b.disabled = true; b.textContent = '…';
            try {
              var res = await apiPost('/ctrl/api/services/delete', { name: sName, also_remove_public: alsoPub });
              if (res.state) adminServicesState = res.state;
              if (window.__cvClearDockerCache) window.__cvClearDockerCache();
              publicCatalog = null;
              servicesBoardDirty = true;
              loadPublicCatalog(true);
              toast(res.message || ('Removed ' + sName));
              renderServicesTab(body);
            } catch (err) {
              toast(err.message, true);
              b.disabled = false; b.textContent = 'Delete';
            }
          });
        });
      }

      drawList();
      document.getElementById('cv-svc-search').addEventListener('input', function (e) { svcFilterQuery = e.target.value; drawList(); });
      document.getElementById('cv-svc-grp').addEventListener('change', function (e) { svcFilterGroup = e.target.value; drawList(); });
    } catch (err) {
      body.innerHTML = '<div style="color:var(--cv-red)">' + escapeHtml(err.message) + '</div>';
    }
  }

  async function openAdminServiceModal(opts) {
    opts = opts || {};
    var bd = document.getElementById('cv-preset-modal-backdrop');
    var modal = document.getElementById('cv-preset-modal');
    if (!bd || !modal) return;

    var st;
    try { st = await loadAdminServices(true); }
    catch (err) { toast(err.message, true); return; }

    var existing = null;
    if (opts.name) {
      var targetLow = String(opts.name).trim().toLowerCase();
      existing = (st.services || []).find(function (x) { return (x.name || '').toLowerCase() === targetLow; }) || null;
    }

    var isEdit = !!existing;
    var defaultHost = (st && st.default_host_ip) || '192.168.1.100';
    var defaultServer = (st && st.default_docker_server) || 'casavault';
    var fb = opts.fallback || {};

    var groups = (st.groups || []).map(function (g) { return g.name; });
    if (!groups.length) groups = ['Media & Reading', 'Photos, Files & Search', 'Downloads & Arr Stack', 'Host, Cloud & Network', 'On-Demand Utilities'];
    var groupColsMap = Object.create(null);
    (st.groups || []).forEach(function (g) { groupColsMap[g.name] = g.columns || 4; });

    var form = existing
      ? JSON.parse(JSON.stringify(existing))
      : {
          name: fb.name || '',
          group: groups[0] || 'Host, Cloud & Network',
          icon: '',
          href: fb.origHref || '',
          remote_url: '',
          description: fb.desc || '',
          monitor_kind: 'docker',
          server: defaultServer,
          container: '',
          site_monitor: '',
          ping: '',
          has_widget: false,
          widget_yaml: ''
        };

    var containers = (st.containers || []).slice();
    if (opts.presetContainer) {
      var pc = containers.find(function (c) { return c.name === opts.presetContainer; });
      if (pc) {
        form.container = pc.name;
        form.monitor_kind = 'docker';
        form.server = defaultServer;
        form.name = pc.suggested_name || pc.name;
        form.icon = pc.suggested_icon || '';
        form.href = pc.suggested_href || '';
      } else {
        form.container = opts.presetContainer;
        form.monitor_kind = 'docker';
        form.server = defaultServer;
      }
    }
    var origName = existing ? existing.name : '';
    var selGroupCols = groupColsMap[form.group] || 4;

    var unaddedCnts = containers.filter(function (c) { return !c.already_on_dashboard; });
    var usedCnts = containers.filter(function (c) { return c.already_on_dashboard; });

    modal.innerHTML =
      '<div class="cv-modal-head">' +
        '<div class="cv-modal-title">' +
          '<span>' + (isEdit ? ('EDIT SERVICE // ' + escapeHtml(existing.name)) : 'ADD SERVICE TO DASHBOARD') + '</span>' +
          (existing && existing.on_public ? '<span class="cv-tag cv-tag-ok">ON PUBLIC</span>' : '') +
        '</div>' +
        '<button type="button" class="cv-btn cv-btn-sm" id="cv-as-close">✕</button>' +
      '</div>' +
      '<div class="cv-modal-body">' +
        '<div id="cv-as-warn"></div>' +
        '<label class="cv-field-label" for="cv-as-picker">Optional Container Picker (Auto-Fill from Docker)</label>' +
        '<select class="cv-select" id="cv-as-picker">' +
          '<option value="">— Manual / Non-Docker Service —</option>' +
          (unaddedCnts.length
            ? '<optgroup label="Not on Dashboard Yet">' +
                unaddedCnts.map(function (c) {
                  var ptxt = c.suggested_port ? (' :' + c.suggested_port) : '';
                  return '<option value="' + escapeHtml(c.name) + '"' + (form.container === c.name ? ' selected' : '') + '>' + escapeHtml(c.name) + ' (' + escapeHtml(c.state) + ptxt + ')</option>';
                }).join('') +
              '</optgroup>'
            : '') +
          (usedCnts.length
            ? '<optgroup label="Already on Dashboard">' +
                usedCnts.map(function (c) {
                  return '<option value="' + escapeHtml(c.name) + '"' + (form.container === c.name ? ' selected' : '') + '>' + escapeHtml(c.name) + ' → ' + escapeHtml(c.dashboard_service_name || '') + '</option>';
                }).join('') +
              '</optgroup>'
            : '') +
        '</select>' +
        '<div class="cv-inline-grid">' +
          '<div><label class="cv-field-label" for="cv-as-name">Display Name</label><input class="cv-input" id="cv-as-name" value="' + escapeHtml(form.name) + '" placeholder="Grafana" maxlength="80" /></div>' +
          '<div><label class="cv-field-label" for="cv-as-icon">Icon</label><input class="cv-input" id="cv-as-icon" value="' + escapeHtml(form.icon) + '" placeholder="grafana.png or mdi-chart-line" maxlength="180" /></div>' +
        '</div>' +
        '<div class="cv-inline-grid">' +
          '<div><label class="cv-field-label" for="cv-as-group">Dashboard Section</label>' +
            '<select class="cv-select" id="cv-as-group">' +
              groups.map(function (g) {
                return '<option value="' + escapeHtml(g) + '"' + (g.toLowerCase() === String(form.group || '').toLowerCase() ? ' selected' : '') + '>' + escapeHtml(g) + '</option>';
              }).join('') +
              '<option value="__custom__">+ New custom section…</option>' +
            '</select>' +
          '</div>' +
          '<div><label class="cv-field-label" for="cv-as-cols">Section Columns (1–6)</label>' +
            '<select class="cv-select" id="cv-as-cols">' +
              [1, 2, 3, 4, 5, 6].map(function (n) {
                return '<option value="' + n + '"' + (n === selGroupCols ? ' selected' : '') + '>' + n + ' Columns</option>';
              }).join('') +
            '</select>' +
          '</div>' +
        '</div>' +
        '<input class="cv-input" id="cv-as-group-custom" style="display:none" placeholder="Enter new section title (e.g. Monitoring & Analytics)" maxlength="80" />' +
        '<label class="cv-field-label" for="cv-as-href">Primary / LAN URL (href · optional for Docker/Ping backends)</label>' +
        '<input class="cv-input" id="cv-as-href" value="' + escapeHtml(form.href) + '" placeholder="http://' + escapeHtml(defaultHost) + ':3000 (leave blank for internal DB/cache)" />' +
        '<label class="cv-field-label" for="cv-as-remote">Remote HTTPS URL (Optional · Reverse Proxy LAN↔HTTPS Switch)</label>' +
        '<input class="cv-input" id="cv-as-remote" value="' + escapeHtml(form.remote_url || '') + '" placeholder="https://service.homelab.example.com (optional)" />' +
        '<label class="cv-field-label" for="cv-as-desc">Description</label>' +
        '<input class="cv-input" id="cv-as-desc" value="' + escapeHtml(form.description || '') + '" placeholder="Short card subtitle" maxlength="180" />' +
        '<label class="cv-field-label">Status Dot &amp; Live Stats Source</label>' +
        '<div class="cv-pill-bar" id="cv-as-mon-pills">' +
          '<button type="button" class="cv-pill' + (form.monitor_kind === 'docker' ? ' active' : '') + '" data-mk="docker">🐳 Docker Stats + Dot</button>' +
          '<button type="button" class="cv-pill' + (form.monitor_kind === 'siteMonitor' ? ' active' : '') + '" data-mk="siteMonitor">🌐 HTTP Monitor Dot</button>' +
          '<button type="button" class="cv-pill' + (form.monitor_kind === 'ping' ? ' active' : '') + '" data-mk="ping">📡 Ping Host Dot</button>' +
          '<button type="button" class="cv-pill' + (form.monitor_kind === 'none' ? ' active' : '') + '" data-mk="none">○ None</button>' +
        '</div>' +
        '<div id="cv-as-mon-docker" style="display:' + (form.monitor_kind === 'docker' ? 'block' : 'none') + '">' +
          '<div class="cv-inline-grid">' +
            '<div><label class="cv-field-label" for="cv-as-cnt">Container Name</label><input class="cv-input" id="cv-as-cnt" value="' + escapeHtml(form.container || '') + '" placeholder="exact container name" /></div>' +
            '<div><label class="cv-field-label" for="cv-as-srv">Docker Server</label><input class="cv-input" id="cv-as-srv" value="' + escapeHtml(form.server || defaultServer) + '" placeholder="' + escapeHtml(defaultServer) + '" /></div>' +
          '</div>' +
        '</div>' +
        '<div id="cv-as-mon-site" style="display:' + (form.monitor_kind === 'siteMonitor' ? 'block' : 'none') + '">' +
          '<label class="cv-field-label" for="cv-as-sitemon">HTTP Status Monitor URL</label>' +
          '<input class="cv-input" id="cv-as-sitemon" value="' + escapeHtml(form.site_monitor || form.href || '') + '" placeholder="http://' + escapeHtml(defaultHost) + ':3000/api/health" />' +
        '</div>' +
        '<div id="cv-as-mon-ping" style="display:' + (form.monitor_kind === 'ping' ? 'block' : 'none') + '">' +
          '<label class="cv-field-label" for="cv-as-ping">Ping Host / IP</label>' +
          '<input class="cv-input" id="cv-as-ping" value="' + escapeHtml(form.ping || '') + '" placeholder="192.168.1.x" />' +
        '</div>' +
        '<details class="cv-details"' + (form.has_widget ? ' open' : '') + '>' +
          '<summary>Optional Homepage Widget (YAML / JSON)</summary>' +
          '<div style="font-size:11px;color:var(--cv-dim);margin:6px 0">Paste a Homepage <code>widget:</code> block (without the outer <code>widget:</code> line). Existing secrets or <code>customapi</code> work immediately; brand-new <code>{{HOMEPAGE_VAR_*}}</code> vars require adding them to <code>admin.env</code> + recreating <code>homepage-admin</code>.</div>' +
          '<div class="cv-pill-bar">' +
            '<button type="button" class="cv-pill" id="cv-as-tpl-key">+ Template: API Key</button>' +
            '<button type="button" class="cv-pill" id="cv-as-tpl-custom">+ Template: CustomAPI</button>' +
            '<button type="button" class="cv-pill" id="cv-as-tpl-clr">Clear Widget</button>' +
          '</div>' +
          '<textarea class="cv-textarea" id="cv-as-widget" placeholder="type: sonarr&#10;url: http://' + escapeHtml(defaultHost) + ':8989&#10;key: &quot;{{HOMEPAGE_VAR_KEY}}&quot;">' + escapeHtml(form.widget_yaml || '') + '</textarea>' +
        '</details>' +
      '</div>' +
      '<div class="cv-modal-foot">' +
        (isEdit
          ? '<button type="button" class="cv-btn cv-btn-danger" id="cv-as-del">🗑 Delete</button>'
          : '') +
        '<div style="display:flex;gap:8px;margin-left:auto;flex-wrap:wrap">' +
          '<button type="button" class="cv-btn" id="cv-as-cancel">Cancel</button>' +
          '<button type="button" class="cv-btn" id="cv-as-save-stay">Save (Stay Open)</button>' +
          '<button type="button" class="cv-btn cv-btn-primary" id="cv-as-save-reload">💾 Save &amp; Reload</button>' +
        '</div>' +
      '</div>';

    bd.classList.add('open');

    var curMonitor = form.monitor_kind || 'docker';
    function setMonitorKind(mk) {
      curMonitor = mk;
      modal.querySelectorAll('#cv-as-mon-pills [data-mk]').forEach(function (p) {
        p.classList.toggle('active', p.getAttribute('data-mk') === mk);
      });
      document.getElementById('cv-as-mon-docker').style.display = mk === 'docker' ? 'block' : 'none';
      document.getElementById('cv-as-mon-site').style.display = mk === 'siteMonitor' ? 'block' : 'none';
      document.getElementById('cv-as-mon-ping').style.display = mk === 'ping' ? 'block' : 'none';
    }
    modal.querySelectorAll('#cv-as-mon-pills [data-mk]').forEach(function (p) {
      p.addEventListener('click', function () { setMonitorKind(p.getAttribute('data-mk')); });
    });

    var grpSel = document.getElementById('cv-as-group');
    var grpCustom = document.getElementById('cv-as-group-custom');
    var colSel = document.getElementById('cv-as-cols');
    grpSel.addEventListener('change', function () {
      var v = grpSel.value;
      grpCustom.style.display = v === '__custom__' ? 'block' : 'none';
      if (v === '__custom__') {
        grpCustom.focus();
      } else if (groupColsMap[v]) {
        colSel.value = String(groupColsMap[v]);
      }
    });

    async function applyContainerSelection(cName) {
      if (!cName) {
        document.getElementById('cv-as-cnt').value = '';
        return;
      }
      setMonitorKind('docker');
      document.getElementById('cv-as-cnt').value = cName;
      if (!document.getElementById('cv-as-srv').value.trim()) {
        document.getElementById('cv-as-srv').value = defaultServer;
      }
      var match = containers.find(function (c) { return c.name === cName; });
      var nameIn = document.getElementById('cv-as-name');
      var iconIn = document.getElementById('cv-as-icon');
      var hrefIn = document.getElementById('cv-as-href');
      var hrefIsBlankOrStub = !hrefIn.value.trim();
      if (match) {
        if (!nameIn.value.trim() || !isEdit) nameIn.value = match.suggested_name || cName;
        if (!iconIn.value.trim() || !isEdit) iconIn.value = match.suggested_icon || '';
        if (match.suggested_href && (hrefIsBlankOrStub || !isEdit)) hrefIn.value = match.suggested_href;
      }
      // If container was stopped and had no running Ports, inspect HostConfig.PortBindings over Docker socket
      if (!match || !match.suggested_href) {
        try {
          var det = await apiGet('/ctrl/api/services/container-info?name=' + encodeURIComponent(cName));
          if (det) {
            if ((!nameIn.value.trim() || !isEdit) && det.suggested_name) nameIn.value = det.suggested_name;
            if ((!iconIn.value.trim() || !isEdit) && det.suggested_icon) iconIn.value = det.suggested_icon;
            if (det.suggested_href && (hrefIsBlankOrStub || !isEdit)) hrefIn.value = det.suggested_href;
          }
        } catch (_) {}
      }
    }

    document.getElementById('cv-as-picker').addEventListener('change', function (e) {
      applyContainerSelection(e.target.value);
    });
    if (opts.presetContainer && !form.href) {
      applyContainerSelection(opts.presetContainer);
    }

    document.getElementById('cv-as-tpl-key').addEventListener('click', function () {
      var u = document.getElementById('cv-as-href').value.trim() || ('http://' + defaultHost + ':8080');
      document.getElementById('cv-as-widget').value = 'type: radarr\nurl: ' + u + '\nkey: "{{HOMEPAGE_VAR_MY_API_KEY}}"';
    });
    document.getElementById('cv-as-tpl-custom').addEventListener('click', function () {
      var u = document.getElementById('cv-as-href').value.trim() || ('http://' + defaultHost + ':8080/api/stats');
      document.getElementById('cv-as-widget').value = 'type: customapi\nurl: ' + u + '\nmappings:\n  - field: status\n    label: Status';
    });
    document.getElementById('cv-as-tpl-clr').addEventListener('click', function () {
      document.getElementById('cv-as-widget').value = '';
    });

    document.getElementById('cv-as-close').addEventListener('click', closePresetModal);
    document.getElementById('cv-as-cancel').addEventListener('click', closePresetModal);

    async function doSave(shouldReload) {
      var gVal = grpSel.value === '__custom__' ? grpCustom.value.trim() : grpSel.value;
      var payload = {
        original_name: origName,
        name: document.getElementById('cv-as-name').value.trim(),
        group: gVal,
        group_columns: Number(colSel.value) || 4,
        icon: document.getElementById('cv-as-icon').value.trim(),
        href: document.getElementById('cv-as-href').value.trim(),
        remote_url: document.getElementById('cv-as-remote').value.trim(),
        description: document.getElementById('cv-as-desc').value.trim(),
        monitor_kind: curMonitor,
        server: document.getElementById('cv-as-srv').value.trim(),
        container: document.getElementById('cv-as-cnt').value.trim(),
        site_monitor: document.getElementById('cv-as-sitemon').value.trim(),
        ping: document.getElementById('cv-as-ping').value.trim(),
        widget_yaml: document.getElementById('cv-as-widget').value.trim()
      };
      var b1 = document.getElementById('cv-as-save-reload');
      var b2 = document.getElementById('cv-as-save-stay');
      b1.disabled = true; b2.disabled = true;
      try {
        var res = await apiPost('/ctrl/api/services/save', payload);
        if (res.state) {
          adminServicesState = res.state;
          if (Array.isArray(res.state.dual_urls) && res.state.dual_urls.length) {
            replaceDualUrlMap(res.state.dual_urls);
          }
        }
        if (window.__cvClearDockerCache) window.__cvClearDockerCache();
        publicCatalog = null;
        servicesBoardDirty = true;
        loadPublicCatalog(true);
        toast(res.message || 'Service saved');

        if (res.missing_env_vars && res.missing_env_vars.length) {
          document.getElementById('cv-as-warn').innerHTML =
            '<div class="cv-warn-banner"><strong>Action needed for Widget:</strong> Add ' +
            res.missing_env_vars.map(function (v) { return '<code>' + escapeHtml(v) + '</code>'; }).join(', ') +
            ' to <code>admin.env</code> and recreate <code>homepage-admin</code> once, then <button type="button" class="cv-btn cv-btn-sm cv-btn-primary" id="cv-as-warn-rel" style="margin-left:6px">↻ Reload Page</button></div>';
          var wr = document.getElementById('cv-as-warn-rel');
          if (wr) wr.addEventListener('click', function () { window.location.reload(); });
          b1.disabled = false; b2.disabled = false;
          origName = payload.name;
          var dr = document.getElementById('cv-drawer');
          if (dr && dr.classList.contains('open') && currentTab === 'services') {
            renderDrawerTab('services');
          }
          return;
        }
        if (shouldReload) {
          window.location.reload();
          return;
        }
        closePresetModal();
        var dr2 = document.getElementById('cv-drawer');
        if (dr2 && dr2.classList.contains('open') && currentTab === 'services') {
          renderDrawerTab('services');
        }
      } catch (err) {
        toast(err.message, true);
        b1.disabled = false; b2.disabled = false;
      }
    }

    document.getElementById('cv-as-save-reload').addEventListener('click', function () { doSave(true); });
    document.getElementById('cv-as-save-stay').addEventListener('click', function () { doSave(false); });

    var delBtn = document.getElementById('cv-as-del');
    if (delBtn) {
      delBtn.addEventListener('click', async function () {
        if (!confirm('Remove "' + origName + '" from Admin Dashboard?')) return;
        var alsoPub = existing && existing.on_public
          ? confirm('"' + origName + '" is also published on the Public Panel. Remove it from the Public Panel too?')
          : false;
        delBtn.disabled = true;
        try {
          var res = await apiPost('/ctrl/api/services/delete', { name: origName, also_remove_public: alsoPub });
          if (res.state) adminServicesState = res.state;
          if (window.__cvClearDockerCache) window.__cvClearDockerCache();
          publicCatalog = null;
          servicesBoardDirty = true;
          toast(res.message || ('Removed ' + origName));
          window.location.reload();
        } catch (err) {
          toast(err.message, true);
          delBtn.disabled = false;
        }
      });
    }
  }

  // ===== 9D. DOCKER COMPOSE STACKS MANAGER & CONFIG EDITOR =====
  function startStackJobPoll(stackName, jobId, onUpdate) {
    if (stacksState.pollTimers[stackName]) {
      clearInterval(stacksState.pollTimers[stackName]);
      delete stacksState.pollTimers[stackName];
    }
    var ticks = 0;
    stacksState.pollTimers[stackName] = setInterval(async function () {
      ticks++;
      if (ticks > 600) {
        clearInterval(stacksState.pollTimers[stackName]);
        delete stacksState.pollTimers[stackName];
        return;
      }
      var dr = document.getElementById('cv-drawer');
      if ((!dr || !dr.classList.contains('open')) && !document.getElementById('cv-preset-modal-backdrop').classList.contains('open')) {
        clearInterval(stacksState.pollTimers[stackName]);
        delete stacksState.pollTimers[stackName];
        return;
      }
      if (document.visibilityState !== 'visible') return;
      try {
        var r = await apiGet('/ctrl/api/stacks/jobs/' + encodeURIComponent(jobId));
        if (r && r.job) {
          stacksState.jobs[stackName] = r.job;
          if (onUpdate) onUpdate(r.job);
          if (r.job.status !== 'running') {
            clearInterval(stacksState.pollTimers[stackName]);
            delete stacksState.pollTimers[stackName];
            if (window.__cvClearDockerCache) window.__cvClearDockerCache();
            pullOnDemand();
            if (r.job.status === 'done') toast('Stack ' + stackName + ': ' + r.job.action + ' complete');
            else toast(r.job.error || ('Stack ' + stackName + ' failed'), true);
            if (currentTab === 'stacks' && dr && dr.classList.contains('open')) {
              var body = document.getElementById('cv-drawer-body');
              if (body) renderStacksTab(body);
            }
          }
        }
      } catch (_) {}
    }, 1000);
  }

  async function renderStacksTab(body) {
    try {
      var data = await apiGet('/ctrl/api/stacks');
      var stacks = (data && data.stacks) || [];
      var totalRunning = 0, totalCnts = 0;
      stacks.forEach(function (st) {
        totalRunning += st.running_count || 0;
        totalCnts += st.total_count || 0;
        if (st.active_job_id && (!stacksState.jobs[st.name] || stacksState.jobs[st.name].id !== st.active_job_id)) {
          stacksState.jobs[st.name] = {
            id: st.active_job_id,
            stack: st.name,
            action: st.active_job_action || 'running',
            status: 'running',
            output: 'Running stack operation…\n'
          };
        }
      });

      var counts = {
        all: stacks.length,
        multi: stacks.filter(function (s) { return s.total_count > 1; }).length,
        portainer: stacks.filter(function (s) { return s.source === 'portainer'; }).length,
        casaos: stacks.filter(function (s) { return s.source === 'casaos'; }).length,
        compose: stacks.filter(function (s) { return s.source === 'compose'; }).length
      };

      body.innerHTML =
        '<div class="cv-slot-banner">' +
          '<div><strong>' + stacks.length + ' Compose Stack' + (stacks.length === 1 ? '' : 's') + '</strong>' +
          '<div style="font-size:11px;color:var(--cv-dim);margin-top:2px">' + totalRunning + ' / ' + totalCnts + ' stack containers running · manage lifecycle &amp; compose YAML</div></div>' +
          '<button type="button" class="cv-btn cv-btn-sm" id="cv-st-ref">↻ Refresh</button>' +
        '</div>' +
        '<div class="cv-pill-bar" id="cv-st-pills">' +
          [['all', 'All (' + counts.all + ')'], ['multi', 'Multi-Container (' + counts.multi + ')'], ['portainer', 'Portainer (' + counts.portainer + ')'], ['casaos', 'CasaOS (' + counts.casaos + ')'], ['compose', 'Compose (' + counts.compose + ')']].map(function (p) {
            return '<button type="button" class="cv-pill ' + (stacksState.source === p[0] ? 'active' : '') + '" data-st-src="' + p[0] + '">' + p[1] + '</button>';
          }).join('') +
        '</div>' +
        '<input class="cv-input" id="cv-st-search" value="' + escapeHtml(stacksState.search) + '" placeholder="Filter stacks, containers, or compose path…" />' +
        '<div id="cv-st-list"></div>';

      document.getElementById('cv-st-ref').addEventListener('click', function () { renderStacksTab(body); });
      body.querySelectorAll('[data-st-src]').forEach(function (b) {
        b.addEventListener('click', function () {
          stacksState.source = b.getAttribute('data-st-src');
          body.querySelectorAll('[data-st-src]').forEach(function (x) {
            x.classList.toggle('active', x.getAttribute('data-st-src') === stacksState.source);
          });
          drawList();
        });
      });
      document.getElementById('cv-st-search').addEventListener('input', function (e) {
        stacksState.search = e.target.value;
        drawList();
      });

      function drawList() {
        var listEl = document.getElementById('cv-st-list');
        if (!listEl) return;
        var q = (stacksState.search || '').toLowerCase().trim();
        var filtered = stacks.filter(function (st) {
          if (stacksState.source === 'multi' && st.total_count <= 1) return false;
          if (stacksState.source !== 'all' && stacksState.source !== 'multi' && st.source !== stacksState.source) return false;
          if (!q) return true;
          if ((st.name || '').toLowerCase().includes(q) || (st.config_file || '').toLowerCase().includes(q) || (st.source || '').toLowerCase().includes(q)) return true;
          return (st.containers || []).some(function (c) {
            return (c.name || '').toLowerCase().includes(q) || (c.label || '').toLowerCase().includes(q) || (c.service || '').toLowerCase().includes(q);
          });
        });

        if (!filtered.length) {
          listEl.innerHTML = '<div class="cv-row-sub" style="padding:8px 0">No matching compose stacks.</div>';
          return;
        }

        listEl.innerHTML = filtered.map(function (st) {
          var expanded = !!stacksState.expanded[st.name];
          var job = stacksState.jobs[st.name];
          var busy = (job && job.status === 'running') || !!st.active_job_id;
          var dotCls = st.status === 'running' ? 'up' : '';
          var statusTagCls = st.status === 'running' ? 'cv-tag-ok' : (st.status === 'partial' ? 'cv-tag-warn' : '');
          var statusLbl = st.running_count + '/' + st.total_count + (st.status === 'stopped' ? ' STOPPED' : ' UP');
          var envTags = (st.env_files || []).map(function (ef) { return '<span class="cv-tag">' + escapeHtml(ef) + '</span>'; }).join('');

          return '<div class="cv-card-block" data-st-card="' + escapeHtml(st.name) + '">' +
            '<div class="cv-card-top">' +
              '<div class="cv-row-meta">' +
                '<div class="cv-card-title"><span class="cv-dot ' + dotCls + '" style="margin-right:6px"></span>' + escapeHtml(st.name) +
                  (st.protected ? ' <span class="cv-tag cv-tag-warn">CORE</span>' : '') +
                '</div>' +
                '<div class="cv-card-badges">' +
                  '<span class="cv-tag ' + statusTagCls + '">' + escapeHtml(statusLbl) + '</span>' +
                  '<span class="cv-tag">' + escapeHtml(String(st.source || 'compose').toUpperCase()) + '</span>' +
                  envTags +
                  (busy ? '<span class="cv-tag cv-tag-sleep">RUNNING ' + escapeHtml(String((job && job.action) || st.active_job_action || '').toUpperCase()) + '…</span>' : '') +
                '</div>' +
                '<div class="cv-row-sub" style="margin-top:4px" title="' + escapeHtml(st.config_file || st.working_dir || '') + '">' +
                  escapeHtml(st.config_file || st.working_dir || 'Compose file not found') +
                '</div>' +
              '</div>' +
              '<button type="button" class="cv-btn cv-btn-sm" data-st-exp="' + escapeHtml(st.name) + '">' + (expanded ? '▴ Hide' : '▾ ' + st.total_count) + '</button>' +
            '</div>' +
            '<div class="cv-btn-row" style="margin-top:8px">' +
              (st.running_count < st.total_count
                ? '<button type="button" class="cv-btn cv-btn-sm cv-btn-primary" data-st-act="start" data-st-name="' + escapeHtml(st.name) + '" data-st-prot="' + st.protected + '"' + (busy || !st.config_exists ? ' disabled' : '') + '>▶ Start</button>'
                : '') +
              '<button type="button" class="cv-btn cv-btn-sm" data-st-act="restart" data-st-name="' + escapeHtml(st.name) + '" data-st-prot="' + st.protected + '"' + (busy || !st.config_exists ? ' disabled' : '') + '>↻ Restart</button>' +
              (st.running_count > 0
                ? '<button type="button" class="cv-btn cv-btn-sm cv-btn-danger" data-st-act="stop" data-st-name="' + escapeHtml(st.name) + '" data-st-prot="' + st.protected + '"' + (busy || !st.config_exists ? ' disabled' : '') + '>⏹ Stop</button>'
                : '') +
              '<button type="button" class="cv-btn cv-btn-sm" data-st-act="pull-restart" data-st-name="' + escapeHtml(st.name) + '" data-st-prot="' + st.protected + '"' + (busy || !st.config_exists ? ' disabled' : '') + '>⬇ Pull &amp; Restart</button>' +
              (st.editable
                ? '<button type="button" class="cv-btn cv-btn-sm" data-st-edit="' + escapeHtml(st.name) + '"' + (busy ? ' disabled' : '') + '>📝 Edit YAML</button>'
                : '') +
            '</div>' +
            (job ? '<div class="cv-log-box" data-st-log="' + escapeHtml(st.name) + '">' + escapeHtml(job.output || '') + '</div>' : '') +
            (expanded ? (
              '<div class="cv-expand-pane"><div class="cv-stack-cnt-list">' +
              (st.containers || []).map(function (c) {
                var up = c.state === 'running';
                return '<div class="cv-stack-cnt-row">' +
                  '<div class="cv-row-meta">' +
                    '<div class="cv-row-title" style="font-size:12px"><span class="cv-dot ' + (up ? 'up' : '') + '" style="margin-right:6px"></span>' + escapeHtml(c.label) +
                      (c.service && c.service !== c.name ? ' <span class="cv-tag">' + escapeHtml(c.service) + '</span>' : '') +
                      (c.protected ? ' <span class="cv-tag cv-tag-warn">CORE</span>' : '') +
                    '</div>' +
                    '<div class="cv-row-sub">' + escapeHtml(c.name) + ' · ' + escapeHtml(c.status) + '</div>' +
                  '</div>' +
                  '<div class="cv-row-btns">' +
                    (up
                      ? '<button type="button" class="cv-btn cv-btn-sm" data-st-ca="restart" data-st-cn="' + escapeHtml(c.name) + '" data-st-cprot="' + c.protected + '">Restart</button>' +
                        '<button type="button" class="cv-btn cv-btn-sm cv-btn-danger" data-st-ca="stop" data-st-cn="' + escapeHtml(c.name) + '" data-st-cprot="' + c.protected + '">Stop</button>'
                      : '<button type="button" class="cv-btn cv-btn-sm cv-btn-primary" data-st-ca="start" data-st-cn="' + escapeHtml(c.name) + '" data-st-cprot="false">Start</button>') +
                  '</div>' +
                '</div>';
              }).join('') +
              '</div></div>'
            ) : '') +
          '</div>';
        }).join('');

        // Resume active polls for any running jobs
        filtered.forEach(function (st) {
          var job = stacksState.jobs[st.name];
          if (job && job.status === 'running' && !stacksState.pollTimers[st.name]) {
            startStackJobPoll(st.name, job.id, function (updatedJob) {
              var logEl = listEl.querySelector('[data-st-log="' + CSS.escape(st.name) + '"]');
              if (logEl) {
                logEl.textContent = updatedJob.output || '';
                logEl.scrollTop = logEl.scrollHeight;
              }
            });
          }
        });

        listEl.querySelectorAll('[data-st-exp]').forEach(function (b) {
          b.addEventListener('click', function () {
            var nm = b.getAttribute('data-st-exp');
            stacksState.expanded[nm] = !stacksState.expanded[nm];
            drawList();
          });
        });
        listEl.querySelectorAll('[data-st-edit]').forEach(function (b) {
          b.addEventListener('click', function () {
            openStackConfigModal(b.getAttribute('data-st-edit'));
          });
        });
        listEl.querySelectorAll('[data-st-act]').forEach(function (b) {
          b.addEventListener('click', async function () {
            var nm = b.getAttribute('data-st-name');
            var act = b.getAttribute('data-st-act');
            var prot = b.getAttribute('data-st-prot') === 'true';
            if (act === 'pull-restart') {
              if (!confirm('Pull latest image(s) and restart stack "' + nm + '"?' + (prot ? '\n\nWARNING: This is a CORE stack (e.g. VPN, Homepage Auth, or Database).' : ''))) return;
            } else if (prot && (act === 'stop' || act === 'restart')) {
              if (!confirm('Confirm ' + act.toUpperCase() + ' on CORE stack "' + nm + '"?')) return;
            }
            b.disabled = true;
            try {
              var res = await apiPost('/ctrl/api/stacks/' + encodeURIComponent(nm) + '/' + encodeURIComponent(act), {});
              if (res && res.job) {
                stacksState.jobs[nm] = res.job;
                drawList();
                startStackJobPoll(nm, res.job.id, function (updatedJob) {
                  var logEl = document.querySelector('#cv-st-list [data-st-log="' + CSS.escape(nm) + '"]');
                  if (logEl) {
                    logEl.textContent = updatedJob.output || '';
                    logEl.scrollTop = logEl.scrollHeight;
                  }
                });
              }
              toast(res.message || ('Started ' + act + ' on ' + nm));
            } catch (err) {
              toast(err.message, true);
              b.disabled = false;
            }
          });
        });
        listEl.querySelectorAll('[data-st-ca]').forEach(function (b) {
          b.addEventListener('click', async function () {
            var cn = b.getAttribute('data-st-cn'), ca = b.getAttribute('data-st-ca'), prot = b.getAttribute('data-st-cprot') === 'true';
            if (prot && !confirm('Confirm ' + ca.toUpperCase() + ' on core container "' + cn + '"?')) return;
            b.disabled = true;
            try {
              var r = await apiPost('/ctrl/api/containers/' + encodeURIComponent(cn) + '/' + ca, {});
              if (window.__cvClearDockerCache) window.__cvClearDockerCache();
              toast(r.message);
              renderStacksTab(body);
            } catch (err) {
              toast(err.message, true);
              b.disabled = false;
            }
          });
        });
      }

      drawList();
    } catch (err) {
      body.innerHTML = '<div style="color:var(--cv-red)">' + escapeHtml(err.message) + '</div>';
    }
  }

  async function openStackConfigModal(stackName) {
    var bd = document.getElementById('cv-preset-modal-backdrop');
    var modal = document.getElementById('cv-preset-modal');
    if (!bd || !modal) return;

    modal.classList.add('cv-modal-wide');
    modal.innerHTML =
      '<div class="cv-modal-head"><div class="cv-modal-title">STACK CONFIG // ' + escapeHtml(stackName) + '</div>' +
      '<button type="button" class="cv-btn cv-btn-sm" id="cv-sc-close">✕</button></div>' +
      '<div class="cv-modal-body"><div style="color:var(--cv-dim)">Loading compose YAML…</div></div>';
    bd.classList.add('open');
    document.getElementById('cv-sc-close').addEventListener('click', closePresetModal);

    var cfg;
    try {
      cfg = await apiGet('/ctrl/api/stacks/' + encodeURIComponent(stackName) + '/config');
    } catch (err) {
      modal.querySelector('.cv-modal-body').innerHTML = '<div style="color:var(--cv-red)">' + escapeHtml(err.message) + '</div>';
      return;
    }

    var origContent = cfg.content || '';
    var envNote = (cfg.env_files && cfg.env_files.length)
      ? (' · Env files present (not exposed): ' + cfg.env_files.join(', '))
      : '';

    modal.innerHTML =
      '<div class="cv-modal-head">' +
        '<div class="cv-modal-title">' +
          '<span>COMPOSE YAML // ' + escapeHtml(cfg.name) + '</span>' +
          '<span class="cv-tag">' + escapeHtml(String(cfg.source || 'compose').toUpperCase()) + '</span>' +
          (cfg.protected ? '<span class="cv-tag cv-tag-warn">CORE STACK</span>' : '') +
        '</div>' +
        '<button type="button" class="cv-btn cv-btn-sm" id="cv-sc-close2">✕</button>' +
      '</div>' +
      '<div class="cv-modal-body">' +
        '<div class="cv-safe-banner">📄 <strong>' + escapeHtml(cfg.config_file) + '</strong>' + escapeHtml(envNote) + '<br />Every save validates via <code>docker compose config --quiet</code> and writes a timestamped backup before applying.</div>' +
        '<div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:6px;font-family:var(--cv-mono);font-size:11px;color:var(--cv-dim)">' +
          '<span id="cv-sc-meta">' + origContent.split('\n').length + ' lines</span>' +
          '<span id="cv-sc-dirty"></span>' +
        '</div>' +
        '<textarea class="cv-yaml-editor" id="cv-sc-ta" spellcheck="false"></textarea>' +
        '<div id="cv-sc-status"></div>' +
      '</div>' +
      '<div class="cv-modal-foot">' +
        '<div style="display:flex;gap:7px;flex-wrap:wrap">' +
          '<button type="button" class="cv-btn cv-btn-sm" id="cv-sc-val">✓ Validate YAML</button>' +
          '<button type="button" class="cv-btn cv-btn-sm" id="cv-sc-rev">↺ Revert</button>' +
        '</div>' +
        '<div style="display:flex;gap:8px;flex-wrap:wrap;margin-left:auto">' +
          '<button type="button" class="cv-btn" id="cv-sc-cancel">Cancel</button>' +
          '<button type="button" class="cv-btn" id="cv-sc-save">💾 Save Only</button>' +
          '<button type="button" class="cv-btn cv-btn-primary" id="cv-sc-deploy">🚀 Save &amp; Deploy</button>' +
        '</div>' +
      '</div>';

    var ta = document.getElementById('cv-sc-ta');
    var dirtyEl = document.getElementById('cv-sc-dirty');
    var metaEl = document.getElementById('cv-sc-meta');
    var statusEl = document.getElementById('cv-sc-status');
    ta.value = origContent;

    function syncEditorMeta() {
      metaEl.textContent = ta.value.split('\n').length + ' lines · ' + ta.value.length + ' chars';
      dirtyEl.textContent = (ta.value !== origContent) ? '● Unsaved changes' : '';
      dirtyEl.style.color = (ta.value !== origContent) ? 'var(--cv-amber)' : 'var(--cv-dim)';
    }
    syncEditorMeta();

    ta.addEventListener('input', syncEditorMeta);
    ta.addEventListener('keydown', function (e) {
      if (e.key === 'Tab') {
        e.preventDefault();
        var s = ta.selectionStart, end = ta.selectionEnd;
        ta.value = ta.value.substring(0, s) + '  ' + ta.value.substring(end);
        ta.selectionStart = ta.selectionEnd = s + 2;
        syncEditorMeta();
      }
    });

    document.getElementById('cv-sc-close2').addEventListener('click', closePresetModal);
    document.getElementById('cv-sc-cancel').addEventListener('click', closePresetModal);
    document.getElementById('cv-sc-rev').addEventListener('click', function () {
      ta.value = origContent;
      statusEl.innerHTML = '';
      syncEditorMeta();
    });

    async function submitConfig(mode) {
      if (mode === 'deploy' && cfg.protected && !confirm('Save changes and redeploy CORE stack "' + cfg.name + '"?')) return;
      var btns = [document.getElementById('cv-sc-val'), document.getElementById('cv-sc-save'), document.getElementById('cv-sc-deploy')];
      btns.forEach(function (x) { if (x) x.disabled = true; });
      statusEl.innerHTML = '<div class="cv-log-box">Validating YAML with docker compose config…</div>';
      try {
        var r = await apiPost('/ctrl/api/stacks/' + encodeURIComponent(cfg.name) + '/config', {
          content: ta.value,
          validate_only: mode === 'validate',
          deploy: mode === 'deploy'
        });
        if (mode === 'validate') {
          statusEl.innerHTML = '<div class="cv-safe-banner" style="margin-top:8px">' + escapeHtml(r.message || 'Valid Compose YAML') + '</div>';
          btns.forEach(function (x) { if (x) x.disabled = false; });
          return;
        }
        origContent = ta.value;
        syncEditorMeta();
        toast(r.message || 'Saved compose YAML');
        if (mode === 'save') {
          statusEl.innerHTML = '<div class="cv-safe-banner" style="margin-top:8px">' + escapeHtml(r.message) + '</div>';
          btns.forEach(function (x) { if (x) x.disabled = false; });
          return;
        }
        if (r.job) {
          stacksState.jobs[cfg.name] = r.job;
          statusEl.innerHTML = '<div class="cv-log-box" id="cv-sc-job-log">' + escapeHtml(r.job.output || '') + '</div>';
          startStackJobPoll(cfg.name, r.job.id, function (updatedJob) {
            var jl = document.getElementById('cv-sc-job-log');
            if (jl) {
              jl.textContent = updatedJob.output || '';
              jl.scrollTop = jl.scrollHeight;
            }
            if (updatedJob.status !== 'running') {
              btns.forEach(function (x) { if (x) x.disabled = false; });
            }
          });
          if (currentTab === 'stacks') {
            var drBody = document.getElementById('cv-drawer-body');
            if (drBody) renderStacksTab(drBody);
          }
        } else {
          btns.forEach(function (x) { if (x) x.disabled = false; });
        }
      } catch (err) {
        statusEl.innerHTML = '<div class="cv-warn-banner" style="margin-top:8px;border-color:var(--cv-red)">' + escapeHtml(err.message) + '</div>';
        toast(err.message, true);
        btns.forEach(function (x) { if (x) x.disabled = false; });
      }
    }

    document.getElementById('cv-sc-val').addEventListener('click', function () { submitConfig('validate'); });
    document.getElementById('cv-sc-save').addEventListener('click', function () { submitConfig('save'); });
    document.getElementById('cv-sc-deploy').addEventListener('click', function () { submitConfig('deploy'); });
  }

  // ===== 10. BOOT =====
  function attachScopedObserver(container) {
    var obs = new MutationObserver(function () {
      var host = tagServicesHost() || document.getElementById('layout-groups') || document.getElementById('services');
      if (host && obs._cvTarget !== host) {
        obs.disconnect();
        obs._cvTarget = host;
        obs.observe(host, { childList: true, subtree: true });
      }
      scheduleDomSync();
    });
    var host = tagServicesHost() || document.getElementById('layout-groups') || document.getElementById('services');
    if (host) {
      obs._cvTarget = host;
      obs.observe(host, { childList: true, subtree: true });
    } else if (container) {
      obs._cvTarget = container;
      // Shallow watch only until #layout-groups/#services mounts (avoids observing clock/telemetry updates)
      obs.observe(container, { childList: true, subtree: false });
    }
  }

  function boot() {
    var ready = function () {
      ensureFontLoaded('mono');
      ensureFontLoaded('inter');
      buildShell();
      loadAppearance();
      loadPublicCatalog(false);
      initServiceContextMenu();
      rewriteLinksAndStats();
      startClock();
      loadWeather(false);
      startPullLoop();
      attachScopedObserver(document.querySelector('#inner_wrapper > .container') || document.body);
    };
    if (document.querySelector('#inner_wrapper > .container')) ready();
    else setTimeout(ready, 120);
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', boot);
  else boot();
})();
