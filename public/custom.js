/*CV_APPEARANCE_START*/window.__cvPublicAppearance=null;/*CV_APPEARANCE_END*/
/*CV_URLS_START*/window.__cvPublicUrls=null;/*CV_URLS_END*/
(function () {
  if (window.__cvPubLoaded) return;
  window.__cvPubLoaded = true;

  var HOST = window.location.hostname;
  var IS_LOCAL = /^(192\.168\.|10\.|100\.|127\.|localhost$)/i.test(HOST);
  var PUBLIC_LOCAL_URL = 'http://192.168.1.100:3005';
  var PUBLIC_REMOTE_PRIMARY = 'https://home.homelab.example.com';
  var ADMIN_REMOTE_PRIMARY = 'https://admin.homelab.example.com';
  var ADMIN_REMOTE_FALLBACK = 'https://dashboard.homelab.example.com';
  var CTRL_BASE = IS_LOCAL ? ('http://' + HOST + ':3006') : ADMIN_REMOTE_PRIMARY;

  var DUAL_URL_MAP = [
    { local: 'http://192.168.1.100:8097', remote: 'https://jellyfin.homelab.example.com' },
    { local: 'http://192.168.1.100:5055', remote: 'https://jellyseerr.homelab.example.com' },
    { local: 'http://192.168.1.100:5000', remote: 'https://kavita.homelab.example.com' },
    { local: 'http://192.168.1.100:25600', remote: 'https://komga.homelab.example.com' },
    { local: 'http://192.168.1.100:32771', remote: 'https://pdfutils.homelab.example.com' },
    { local: 'http://192.168.1.100:32773', remote: 'https://speedtest.homelab.example.com' },
    { local: 'https://192.168.1.100:3001', remote: 'https://browser.homelab.example.com' }
  ];

  function mergeDualUrls(list) {
    if (!Array.isArray(list)) return;
    list.forEach(function (item) {
      if (!item || !item.local || !item.remote) return;
      var nl = normUrl(item.local);
      for (var i = 0; i < DUAL_URL_MAP.length; i++) {
        if (normUrl(DUAL_URL_MAP[i].local) === nl) {
          DUAL_URL_MAP[i].remote = item.remote;
          return;
        }
      }
      DUAL_URL_MAP.push({ local: item.local, remote: item.remote });
    });
  }
  if (Array.isArray(window.__cvPublicUrls)) {
    DUAL_URL_MAP = window.__cvPublicUrls.filter(function (x) { return x && x.local && x.remote; });
  }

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
  function resolveMediaUrl(u) { if (!u) return ''; return u.startsWith('/ctrl/') ? (CTRL_BASE + u) : u; }

  var syncScheduled = false;
  function scheduleLinks() {
    if (syncScheduled) return;
    syncScheduled = true;
    requestAnimationFrame(function () { syncScheduled = false; rewriteLinks(); });
  }

  function rewriteLinks() {
    document.querySelectorAll('a[href]').forEach(function (a) {
      if (a.closest('#cv-pub-shell') || a.closest('#cv-pub-drawer')) return;
      var orig = a.getAttribute('data-cv-orig-href') || a.getAttribute('href') || '';
      if (!a.getAttribute('data-cv-orig-href')) a.setAttribute('data-cv-orig-href', orig);
      var n = normUrl(orig);
      for (var i = 0; i < DUAL_URL_MAP.length; i++) {
        var e = DUAL_URL_MAP[i];
        if (n === normUrl(e.local) || n === normUrl(e.remote)) {
          var target = IS_LOCAL ? e.local : e.remote;
          if (a.getAttribute('href') !== target) a.setAttribute('href', target);
          break;
        }
      }
    });
  }

  // ===== COLOR HELPERS =====
  function hexToRgb(hex) {
    var h = (hex || '#000000').replace('#', '').trim();
    if (h.length === 3) h = h[0] + h[0] + h[1] + h[1] + h[2] + h[2];
    var num = parseInt(h, 16);
    if (isNaN(num)) return [20, 24, 42];
    return [(num >> 16) & 255, (num >> 8) & 255, num & 255];
  }
  function rgbToHex(r, g, b) {
    return '#' + [r, g, b].map(function (v) { var s = Math.max(0, Math.min(255, Math.round(v))).toString(16); return s.length < 2 ? '0' + s : s; }).join('');
  }
  function rgbStrToHex(str, fb) {
    var parts = String(str || '').split(',').map(function (x) { return parseInt(x.trim(), 10); });
    return (parts.length === 3 && parts.every(function (n) { return !isNaN(n); })) ? rgbToHex(parts[0], parts[1], parts[2]) : (fb || '#ffffff');
  }
  function hexToRgbStr(hex) { var c = hexToRgb(hex); return c[0] + ', ' + c[1] + ', ' + c[2]; }
  function rgbToHsl(r, g, b) {
    r /= 255; g /= 255; b /= 255;
    var max = Math.max(r, g, b), min = Math.min(r, g, b), h = 0, s = 0, l = (max + min) / 2;
    if (max !== min) {
      var d = max - min; s = l > 0.5 ? d / (2 - max - min) : d / (max + min);
      if (max === r) h = ((g - b) / d + (g < b ? 6 : 0)) / 6;
      else if (max === g) h = ((b - r) / d + 2) / 6;
      else h = ((r - g) / d + 4) / 6;
    }
    return [h * 360, s * 100, l * 100];
  }
  function hslToHex(h, s, l) {
    h = ((h % 360) + 360) % 360; s = Math.max(0, Math.min(100, s)) / 100; l = Math.max(0, Math.min(100, l)) / 100;
    var c = (1 - Math.abs(2 * l - 1)) * s, x = c * (1 - Math.abs((h / 60) % 2 - 1)), m = l - c / 2, r = 0, g = 0, b = 0;
    if (h < 60) { r = c; g = x; } else if (h < 120) { r = x; g = c; } else if (h < 180) { g = c; b = x; }
    else if (h < 240) { g = x; b = c; } else if (h < 300) { r = x; b = c; } else { r = c; b = x; }
    return rgbToHex((r + m) * 255, (g + m) * 255, (b + m) * 255);
  }
  function relLum(rgb) {
    var a = rgb.map(function (v) { v /= 255; return v <= 0.03928 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4); });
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
  function computePalette(slot, mode) {
    return new Promise(function (resolve) {
      if (slot.kind === 'color') { var c = hexToRgb(slot.color); return resolve(paletteFromSamples(c, c)); }
      if (slot.kind === 'gradient') {
        var c1 = hexToRgb(slot.grad_c1), c2 = hexToRgb(slot.grad_c2), c3 = hexToRgb(slot.grad_c3);
        var avg = [(c1[0] + c2[0] + c3[0]) / 3, (c1[1] + c2[1] + c3[1]) / 3, (c1[2] + c2[2] + c3[2]) / 3];
        var best = c1, bestS = -1;
        [c1, c2, c3].forEach(function (rgb) { var s = rgbToHsl(rgb[0], rgb[1], rgb[2])[1]; if (s > bestS) { bestS = s; best = rgb; } });
        return resolve(paletteFromSamples(avg, best));
      }
      if (slot.kind === 'live') {
        var pk = slot.live_preset;
        if (LIVE_PALETTES[pk + '_' + mode]) pk = pk + '_' + mode;
        var lp = LIVE_PALETTES[pk] || (mode === 'dark' ? LIVE_PALETTES.starfield : LIVE_PALETTES.aurora_light);
        return resolve(paletteFromSamples(lp.avg, lp.vivid));
      }
      if (slot.kind === 'image' && slot.media_url) {
        var img = new Image(); img.crossOrigin = 'anonymous';
        img.onload = function () {
          try {
            var cv = document.createElement('canvas'); cv.width = 40; cv.height = 40;
            var ctx = cv.getContext('2d'); ctx.drawImage(img, 0, 0, 40, 40);
            var data = ctx.getImageData(0, 0, 40, 40).data;
            var rs = 0, gs = 0, bs = 0, cnt = 0, vb = [116, 108, 255], vs = -1;
            for (var i = 0; i < data.length; i += 4) {
              var r = data[i], g = data[i + 1], b = data[i + 2];
              rs += r; gs += g; bs += b; cnt++;
              var hsl = rgbToHsl(r, g, b), sc = hsl[1] * (1 - Math.abs(hsl[2] - 52) / 60);
              if (sc > vs) { vs = sc; vb = [r, g, b]; }
            }
            var f = 1 - ((slot.bg_dim || 0) / 100);
            resolve(paletteFromSamples([rs / cnt * f, gs / cnt * f, bs / cnt * f], vb));
          } catch (_) { resolve(paletteFromSamples(mode === 'dark' ? [16, 20, 38] : [236, 236, 245], [116, 108, 255])); }
        };
        img.onerror = function () { resolve(paletteFromSamples(mode === 'dark' ? [16, 20, 38] : [236, 236, 245], [116, 108, 255])); };
        img.src = resolveMediaUrl(slot.media_url);
        return;
      }
      resolve(paletteFromSamples(mode === 'dark' ? [14, 18, 34] : [234, 238, 248], [116, 128, 255]));
    });
  }

  // ===== STROBE-FREE 24FPS CANVAS ENGINE =====
  var canvasAnimId = null, canvasResizeHandler = null, activeCanvasMode = null;
  function stopCanvasAnim() {
    if (canvasAnimId) { cancelAnimationFrame(canvasAnimId); canvasAnimId = null; }
    if (canvasResizeHandler) { window.removeEventListener('resize', canvasResizeHandler); canvasResizeHandler = null; }
  }
  function startCanvasPreset(canvas, preset, isDark, motion) {
    stopCanvasAnim();
    activeCanvasMode = { canvas: canvas, preset: preset, isDark: isDark, motion: motion || 'smooth' };
    var ctx = canvas.getContext('2d', { alpha: false });
    function resize() { canvas.width = Math.min(window.innerWidth, 960); canvas.height = Math.min(window.innerHeight, 600); }
    resize(); canvasResizeHandler = resize; window.addEventListener('resize', canvasResizeHandler);
    var items = [];
    if (preset === 'starfield') {
      for (var i = 0; i < 95; i++) items.push({ x: Math.random(), y: Math.random(), r: Math.random() * 1.5 + 0.5, sp: Math.random() * 0.00022 + 0.00005, ph: Math.random() * 6.28 });
    } else if (preset === 'bokeh') {
      var cols = isDark
        ? ['rgba(139,108,255,0.22)', 'rgba(46,230,197,0.18)', 'rgba(255,92,168,0.18)', 'rgba(92,168,255,0.20)']
        : ['rgba(255,152,120,0.28)', 'rgba(162,138,255,0.26)', 'rgba(96,216,188,0.26)', 'rgba(122,188,255,0.26)'];
      for (var j = 0; j < 18; j++) items.push({ x: Math.random(), y: Math.random(), r: Math.random() * 90 + 44, vx: (Math.random() - 0.5) * 0.0004, vy: (Math.random() - 0.5) * 0.0004, c: cols[j % cols.length] });
    }
    var speedMult = motion === 'calm' ? 0.45 : 1.0, minInterval = motion === 'calm' ? 66 : 42, lastTs = 0, t = 0;
    function drawFrame() {
      var w = canvas.width, h = canvas.height;
      if (preset === 'starfield') {
        var bg = ctx.createLinearGradient(0, 0, w, h);
        bg.addColorStop(0, '#050817'); bg.addColorStop(0.5, '#0c112b'); bg.addColorStop(1, '#140c29');
        ctx.fillStyle = bg; ctx.fillRect(0, 0, w, h);
        var g1 = ctx.createRadialGradient(w * (0.2 + Math.sin(t * 0.2) * 0.05), h * 0.25, 10, w * 0.2, h * 0.25, w * 0.48);
        g1.addColorStop(0, 'rgba(116,92,255,0.24)'); g1.addColorStop(1, 'transparent'); ctx.fillStyle = g1; ctx.fillRect(0, 0, w, h);
        items.forEach(function (s) {
          s.y -= s.sp * speedMult; if (s.y < 0) { s.y = 1; s.x = Math.random(); }
          ctx.fillStyle = 'rgba(235,240,255,' + (0.58 + 0.36 * Math.sin(t * 0.7 + s.ph)).toFixed(2) + ')';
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
          for (var x = 0; x <= w; x += 24) ctx.lineTo(x, baseY + Math.sin(x * 0.0055 + t * (0.55 + idx * 0.2) + idx * 2) * (24 + idx * 10));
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
      if (ts - lastTs >= minInterval) { lastTs = ts; t += 0.022 * speedMult; drawFrame(); }
      canvasAnimId = requestAnimationFrame(tick);
    }
    canvasAnimId = requestAnimationFrame(tick);
  }
  document.addEventListener('visibilitychange', function () {
    var vid = document.querySelector('#cv-wallpaper-root video');
    if (document.visibilityState === 'visible') {
      document.documentElement.classList.remove('cv-tab-hidden');
      startClock();
      if (activeCanvasMode && !canvasAnimId && activeCanvasMode.motion !== 'static') {
        startCanvasPreset(activeCanvasMode.canvas, activeCanvasMode.preset, activeCanvasMode.isDark, activeCanvasMode.motion);
      }
      if (vid) vid.play().catch(function () {});
    } else {
      document.documentElement.classList.add('cv-tab-hidden');
      stopClock();
      stopCanvasAnim();
      if (vid) vid.pause();
    }
  });

  // ===== SERVER SYNC + LOCAL OVERRIDE (RESPECTS NEWER ADMIN SERVER UPDATES!) =====
  var DEFAULT_PUB = {
    updated_at: 0,
    public_light: {
      kind: 'live', live_preset: 'aurora', motion: 'smooth', color: '#f3effc', grad_c1: '#ffd1bd', grad_c2: '#d4c7ff', grad_c3: '#b6f0df', grad_angle: 135,
      bg_blur: 0, bg_dim: 0, glass_opacity: 28, glass_blur: 18, glass_saturation: 135, border_opacity: 52, card_radius: 16, font_family: 'inter', auto_theme: true,
      palette: { is_dark: false, accent: '#6344f5', accent2: '#0a9d84', heading: '#141422', text: '#181928', muted: '#4e506b', glass_tint: '255, 255, 255', glass_border: '255, 255, 255' }
    },
    public_dark: {
      kind: 'live', live_preset: 'starfield', motion: 'smooth', color: '#070a14', grad_c1: '#130f33', grad_c2: '#0a2238', grad_c3: '#1d0f2e', grad_angle: 140,
      bg_blur: 0, bg_dim: 10, glass_opacity: 24, glass_blur: 18, glass_saturation: 135, border_opacity: 18, card_radius: 16, font_family: 'inter', auto_theme: true,
      palette: { is_dark: true, accent: '#8b6cff', accent2: '#38e8cb', heading: '#f4f6ff', text: '#eceeff', muted: '#b5bad8', glass_tint: '14, 18, 34', glass_border: '255, 255, 255' }
    }
  };

  function getServerAppearance() {
    var src = window.__cvPublicAppearance || DEFAULT_PUB;
    return {
      updated_at: src.updated_at || 0,
      public_dark: src.public_dark || DEFAULT_PUB.public_dark,
      public_light: src.public_light || DEFAULT_PUB.public_light
    };
  }
  function getLocalOverride() {
    try { return JSON.parse(localStorage.getItem('cv_pub_appearance_override') || 'null'); } catch (_) { return null; }
  }
  function getEffectiveSlot(mode) {
    var key = mode === 'dark' ? 'public_dark' : 'public_light';
    var srv = getServerAppearance();
    var ov = getLocalOverride();
    // Use local override ONLY if created AFTER the latest Admin server update!
    if (ov && ov[key] && (ov.saved_at || 0) >= (srv.updated_at || 0)) return ov[key];
    return srv[key];
  }
  function getTheme() { return localStorage.getItem('cv_pub_theme') || 'light'; }

  function applyPublicTheme(mode) {
    var slot = getEffectiveSlot(mode);
    var pal = slot.palette || {};
    var isDark = (typeof pal.is_dark === 'boolean') ? pal.is_dark : (mode === 'dark');
    var polarity = isDark ? 'dark' : 'light';

    var html = document.documentElement;
    html.setAttribute('data-cv-theme', polarity);
    html.setAttribute('data-cv-motion', slot.motion || 'smooth');
    html.classList.remove(polarity === 'dark' ? 'light' : 'dark');
    html.classList.add(polarity);
    localStorage.setItem('cv_pub_theme', mode);
    localStorage.setItem('theme-mode', polarity);
    var btn = document.getElementById('cv-pub-theme');
    if (btn) btn.textContent = mode === 'light' ? '☾ Dark' : '☀ Light';

    var r = html.style;
    var safeBlur = Math.min(24, Math.max(4, slot.glass_blur || 18));
    var safeSat = Math.min(160, Math.max(100, slot.glass_saturation || 135));
    var borderOp = Math.min(80, Math.max(6, slot.border_opacity || (isDark ? 18 : 52))) / 100;
    var cardRad = Math.min(24, Math.max(8, slot.card_radius || 16));

    r.setProperty('--cv-font', FONT_STACKS[slot.font_family] || FONT_STACKS.inter);
    ensureFontLoaded(slot.font_family || 'inter');
    r.setProperty('--cv-radius', cardRad + 'px');
    r.setProperty('--cv-accent', pal.accent || (isDark ? '#8b6cff' : '#6344f5'));
    r.setProperty('--cv-accent2', pal.accent2 || (isDark ? '#38e8cb' : '#0a9d84'));
    r.setProperty('--cv-heading', pal.heading || (isDark ? '#f4f6ff' : '#141422'));
    r.setProperty('--cv-text', pal.text || (isDark ? '#eceeff' : '#181928'));
    r.setProperty('--cv-dim', pal.muted || (isDark ? '#b5bad8' : '#4e506b'));
    r.setProperty('--cv-glass-tint', pal.glass_tint || (isDark ? '14, 18, 34' : '255, 255, 255'));
    r.setProperty('--cv-glass-border', pal.glass_border || '255, 255, 255');
    r.setProperty('--cv-glass-alpha', ((slot.glass_opacity || 26) / 100).toFixed(2));
    r.setProperty('--cv-glass-alpha-hover', Math.min(0.65, ((slot.glass_opacity || 26) + 10) / 100).toFixed(2));
    r.setProperty('--cv-glass-blur', safeBlur + 'px');
    r.setProperty('--cv-glass-sat', safeSat + '%');
    r.setProperty('--cv-border-alpha', borderOp.toFixed(2));
    r.setProperty('--cv-border-hot-alpha', Math.min(0.92, borderOp + 0.28).toFixed(2));

    var wpRoot = document.getElementById('cv-wallpaper-root');
    if (!wpRoot) {
      wpRoot = document.createElement('div');
      wpRoot.id = 'cv-wallpaper-root';
      document.body.insertBefore(wpRoot, document.body.firstChild);
    }
    stopCanvasAnim();
    activeCanvasMode = null;
    wpRoot.innerHTML = '';
    wpRoot.style.background = isDark ? '#070914' : '#f0effa';
    var blurCss = slot.bg_blur > 0 ? ('blur(' + Math.min(24, slot.bg_blur) + 'px)') : 'none';

    if (slot.kind === 'color') {
      wpRoot.style.background = slot.color || '#0a0f1f';
    } else if (slot.kind === 'gradient') {
      wpRoot.style.background = 'linear-gradient(' + (slot.grad_angle || 135) + 'deg, ' + slot.grad_c1 + ' 0%, ' + slot.grad_c2 + ' 50%, ' + slot.grad_c3 + ' 100%)';
    } else if (slot.kind === 'image' && slot.media_url) {
      var img = document.createElement('img'); img.id = 'cv-wp-media'; img.src = resolveMediaUrl(slot.media_url); img.alt = ''; img.style.filter = blurCss;
      wpRoot.appendChild(img);
    } else if (slot.kind === 'video' && slot.media_url) {
      var vid = document.createElement('video'); vid.id = 'cv-wp-media'; vid.src = resolveMediaUrl(slot.media_url);
      vid.autoplay = true; vid.muted = true; vid.loop = true; vid.playsInline = true; vid.style.filter = blurCss;
      wpRoot.appendChild(vid);
    } else {
      var lp = slot.live_preset || (mode === 'dark' ? 'starfield' : 'aurora');
      if (lp === 'starfield' || lp === 'ocean' || lp === 'bokeh') {
        var cv = document.createElement('canvas'); cv.id = 'cv-wp-canvas';
        wpRoot.appendChild(cv); startCanvasPreset(cv, lp, mode === 'dark', slot.motion || 'smooth');
      } else {
        var div = document.createElement('div'); div.id = 'cv-wp-live-css';
        var cls = 'cv-live-layer ';
        if (lp === 'aurora') cls += (mode === 'dark' ? 'cv-live-aurora-dark' : 'cv-live-aurora-light');
        else if (lp === 'sunset_silk') cls += (mode === 'dark' ? 'cv-live-sunset-dark' : 'cv-live-sunset-light');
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

  // ===== WEATHER & CLOCK =====
  var FALLBACK_LOC = { lat: 19.1136, lon: 72.8697, label: 'Mumbai, Andheri East' };
  var WMO_ICON = {
    0: '☀', 1: '🌤', 2: '⛅', 3: '☁', 45: '🌫', 48: '🌫',
    51: '🌦', 53: '🌦', 55: '🌧', 61: '🌧', 63: '🌧', 65: '🌧',
    71: '❄', 80: '🌦', 81: '🌧', 82: '⛈', 95: '⛈', 96: '⛈', 99: '⛈'
  };
  function escapeHtml(s) { return String(s == null ? '' : s).replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;'); }
  function renderWeather(p) {
    var el = document.getElementById('cv-pub-weather');
    if (!el || !p) return;
    el.innerHTML = '<span>' + p.icon + ' ' + p.temp + '°C</span> <small>' + escapeHtml(p.label) + '</small>';
  }
  async function fetchWeatherFor(lat, lon, label) {
    var url = 'https://api.open-meteo.com/v1/forecast?latitude=' + encodeURIComponent(lat) + '&longitude=' + encodeURIComponent(lon) + '&current=temperature_2m,weather_code&timezone=auto';
    var res = await fetch(url); var d = await res.json(); var c = d.current || {};
    var payload = { at: Date.now(), label: label, temp: Math.round(c.temperature_2m), icon: WMO_ICON[c.weather_code] || '⛅' };
    localStorage.setItem('cv_pub_weather_cache', JSON.stringify(payload));
    renderWeather(payload);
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
        var cached = JSON.parse(localStorage.getItem('cv_pub_weather_cache') || 'null');
        if (cached && (Date.now() - cached.at) < 15 * 60 * 1000) { renderWeather(cached); return; }
      }
      if (forceGeo && navigator.geolocation) {
        navigator.geolocation.getCurrentPosition(function (pos) {
          fetchWeatherFor(pos.coords.latitude.toFixed(4), pos.coords.longitude.toFixed(4), 'Your Location');
        }, function () { loadWeatherByIP(); }, { timeout: 5000 });
        return;
      }
      await loadWeatherByIP();
    } catch (_) {
      try { await fetchWeatherFor(FALLBACK_LOC.lat, FALLBACK_LOC.lon, FALLBACK_LOC.label); } catch (__) {}
    }
  }
  var clockTimer = null;
  function updateClock() {
    var now = new Date();
    var t = document.getElementById('cv-pub-time'), d = document.getElementById('cv-pub-date');
    if (t) t.textContent = now.toLocaleTimeString([], { hour12: false, hour: '2-digit', minute: '2-digit', second: '2-digit' });
    if (d) d.textContent = now.toLocaleDateString([], { weekday: 'short', day: '2-digit', month: 'short', year: 'numeric' });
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

  // ===== PUBLIC LOCAL APPEARANCE & THEMING DRAWER (SEPARATE DARK & LIGHT!) =====
  var pubEditMode = 'light';
  function openPubDrawer() {
    pubEditMode = getTheme();
    document.getElementById('cv-pub-drawer').classList.add('open');
    document.getElementById('cv-pub-backdrop').classList.add('open');
    renderPubDrawer();
  }
  function closePubDrawer() {
    document.getElementById('cv-pub-drawer').classList.remove('open');
    document.getElementById('cv-pub-backdrop').classList.remove('open');
  }
  function renderPubDrawer() {
    var key = pubEditMode === 'dark' ? 'public_dark' : 'public_light';
    var slot = JSON.parse(JSON.stringify(getEffectiveSlot(pubEditMode)));
    if (!slot.palette) slot.palette = DEFAULT_PUB[key].palette;
    var body = document.getElementById('cv-pub-drawer-body');

    function saveLocal() {
      var ov = getLocalOverride() || {};
      ov[key] = slot;
      ov.saved_at = Math.floor(Date.now() / 1000) + 2;
      localStorage.setItem('cv_pub_appearance_override', JSON.stringify(ov));
      applyPublicTheme(pubEditMode);
    }

    function draw() {
      var pal = slot.palette || {};
      var isAuto = slot.auto_theme !== false;
      var tintHex = rgbStrToHex(pal.glass_tint, pal.is_dark ? '#0e1222' : '#ffffff');
      body.innerHTML =
        '<div class="cv-section-h">Public Mode Profile</div>' +
        '<div class="cv-grid-2">' +
          '<button class="cv-seg ' + (pubEditMode === 'light' ? 'active' : '') + '" data-pmode="light">☀ Public · Light</button>' +
          '<button class="cv-seg ' + (pubEditMode === 'dark' ? 'active' : '') + '" data-pmode="dark">☾ Public · Dark</button>' +
        '</div>' +
        '<div style="font-size:11.5px;color:var(--cv-dim);margin-bottom:10px">Saved per browser. To set global defaults for all devices, use Admin → Controls → 🎨 Appearance → Public Panel.</div>' +
        '<div class="cv-section-h">Wallpaper</div>' +
        '<div class="cv-grid-3">' +
          '<button class="cv-seg ' + (slot.kind === 'live' ? 'active' : '') + '" data-pk="live">✨ Live</button>' +
          '<button class="cv-seg ' + (slot.kind === 'gradient' ? 'active' : '') + '" data-pk="gradient">🌈 Gradient</button>' +
          '<button class="cv-seg ' + (slot.kind === 'color' ? 'active' : '') + '" data-pk="color">🎨 Solid</button>' +
          '<button class="cv-seg ' + (slot.kind === 'image' ? 'active' : '') + '" data-pk="image">🖼 Image/GIF</button>' +
          '<button class="cv-seg ' + (slot.kind === 'video' ? 'active' : '') + '" data-pk="video">🎬 Video</button>' +
        '</div>' +
        (slot.kind === 'live' ? '<div class="cv-grid-2">' +
          [['aurora', 'Aurora Drift'], ['neon_mesh', 'Neon Mesh'], ['starfield', 'Starfield'], ['ocean', 'Ocean Waves'], ['bokeh', 'Glass Bokeh'], ['sunset_silk', 'Sunset Silk']].map(function (p) {
            return '<button class="cv-seg ' + (slot.live_preset === p[0] ? 'active' : '') + '" data-pl="' + p[0] + '">' + p[1] + '</button>';
          }).join('') + '</div><div class="cv-grid-3">' +
          [['smooth', 'Smooth'], ['calm', 'Calm'], ['static', 'Static']].map(function (m) {
            return '<button class="cv-seg ' + ((slot.motion || 'smooth') === m[0] ? 'active' : '') + '" data-pm="' + m[0] + '">' + m[1] + '</button>';
          }).join('') + '</div>' : '') +
        (slot.kind === 'color' ? '<div class="cv-color-row"><label class="cv-color-pick">Color <input type="color" id="cv-pcol" value="' + escapeHtml(slot.color) + '" /></label></div>' : '') +
        (slot.kind === 'gradient' ? '<div class="cv-color-row">' +
          '<label class="cv-color-pick">1 <input type="color" id="cv-pg1" value="' + escapeHtml(slot.grad_c1) + '" /></label>' +
          '<label class="cv-color-pick">2 <input type="color" id="cv-pg2" value="' + escapeHtml(slot.grad_c2) + '" /></label>' +
          '<label class="cv-color-pick">3 <input type="color" id="cv-pg3" value="' + escapeHtml(slot.grad_c3) + '" /></label></div>' : '') +
        ((slot.kind === 'image' || slot.kind === 'video') ? '<input class="cv-input" id="cv-pmurl" placeholder="https://... wallpaper URL" value="' + escapeHtml(slot.media_url || '') + '" /><button class="cv-btn cv-btn-primary" id="cv-papply" style="margin-bottom:10px">Apply URL</button>' : '') +
        '<div class="cv-section-h">Theming & Typography</div>' +
        '<div class="cv-grid-2">' +
          '<button class="cv-seg ' + (isAuto ? 'active' : '') + '" data-pauto="true">✨ Auto Theme</button>' +
          '<button class="cv-seg ' + (!isAuto ? 'active' : '') + '" data-pauto="false">🎛 Custom</button>' +
        '</div>' +
        '<div class="cv-color-row">' +
          '<label class="cv-color-pick">Accent 1 <input type="color" id="cv-pa1" value="' + escapeHtml(pal.accent || '#6344f5') + '" /></label>' +
          '<label class="cv-color-pick">Accent 2 <input type="color" id="cv-pa2" value="' + escapeHtml(pal.accent2 || '#0a9d84') + '" /></label>' +
          '<label class="cv-color-pick">Heading <input type="color" id="cv-ph" value="' + escapeHtml(pal.heading || '#141422') + '" /></label>' +
          '<label class="cv-color-pick">Text <input type="color" id="cv-pt" value="' + escapeHtml(pal.text || '#181928') + '" /></label>' +
          '<label class="cv-color-pick">Glass <input type="color" id="cv-pgt" value="' + escapeHtml(tintHex) + '" /></label>' +
        '</div>' +
        '<select class="cv-select" id="cv-pfont">' +
          '<option value="inter"' + ((slot.font_family || 'inter') === 'inter' ? ' selected' : '') + '>Inter Tight</option>' +
          '<option value="space"' + (slot.font_family === 'space' ? ' selected' : '') + '>Space Grotesk</option>' +
          '<option value="jakarta"' + (slot.font_family === 'jakarta' ? ' selected' : '') + '>Plus Jakarta Sans</option>' +
          '<option value="outfit"' + (slot.font_family === 'outfit' ? ' selected' : '') + '>Outfit</option>' +
          '<option value="mono"' + (slot.font_family === 'mono' ? ' selected' : '') + '>JetBrains Mono</option>' +
          '<option value="system"' + (slot.font_family === 'system' ? ' selected' : '') + '>System UI</option>' +
        '</select>' +
        '<div class="cv-slider-row"><span>Opacity</span><input type="range" id="cv-pop" min="6" max="55" value="' + (slot.glass_opacity || 26) + '" /><span>' + (slot.glass_opacity || 26) + '%</span></div>' +
        '<div class="cv-slider-row"><span>Blur</span><input type="range" id="cv-pbl" min="4" max="24" value="' + Math.min(24, slot.glass_blur || 18) + '" /><span>' + Math.min(24, slot.glass_blur || 18) + 'px</span></div>' +
        '<div class="cv-slider-row"><span>Radius</span><input type="range" id="cv-prad" min="8" max="24" value="' + (slot.card_radius || 16) + '" /><span>' + (slot.card_radius || 16) + 'px</span></div>' +
        '<div style="margin-top:12px"><button class="cv-btn" id="cv-preset">↺ Reset to Admin Server Default</button></div>';

      body.querySelectorAll('[data-pmode]').forEach(function (b) {
        b.addEventListener('click', function () {
          pubEditMode = b.getAttribute('data-pmode');
          applyPublicTheme(pubEditMode);
          renderPubDrawer();
        });
      });
      async function wpChanged() {
        if (slot.auto_theme !== false) slot.palette = await computePalette(slot, pubEditMode);
        saveLocal();
      }
      body.querySelectorAll('[data-pk]').forEach(function (b) { b.addEventListener('click', async function () { slot.kind = b.getAttribute('data-pk'); await wpChanged(); draw(); }); });
      body.querySelectorAll('[data-pl]').forEach(function (b) { b.addEventListener('click', async function () { slot.live_preset = b.getAttribute('data-pl'); await wpChanged(); draw(); }); });
      body.querySelectorAll('[data-pm]').forEach(function (b) { b.addEventListener('click', function () { slot.motion = b.getAttribute('data-pm'); saveLocal(); draw(); }); });
      body.querySelectorAll('[data-pauto]').forEach(function (b) {
        b.addEventListener('click', async function () {
          slot.auto_theme = b.getAttribute('data-pauto') === 'true';
          if (slot.auto_theme) slot.palette = await computePalette(slot, pubEditMode);
          saveLocal(); draw();
        });
      });
      var pc = document.getElementById('cv-pcol'); if (pc) pc.addEventListener('input', async function () { slot.color = pc.value; await wpChanged(); });
      ['cv-pg1', 'cv-pg2', 'cv-pg3'].forEach(function (id, idx) {
        var el = document.getElementById(id);
        if (el) el.addEventListener('input', async function () { if (idx === 0) slot.grad_c1 = el.value; if (idx === 1) slot.grad_c2 = el.value; if (idx === 2) slot.grad_c3 = el.value; await wpChanged(); });
      });
      var pa = document.getElementById('cv-papply'); if (pa) pa.addEventListener('click', async function () { slot.media_url = document.getElementById('cv-pmurl').value.trim(); await wpChanged(); });
      function bindPCol(id, fn) { var el = document.getElementById(id); if (el) el.addEventListener('input', function () { slot.auto_theme = false; fn(el.value); saveLocal(); }); }
      bindPCol('cv-pa1', function (v) { slot.palette.accent = v; });
      bindPCol('cv-pa2', function (v) { slot.palette.accent2 = v; });
      bindPCol('cv-ph', function (v) { slot.palette.heading = v; });
      bindPCol('cv-pt', function (v) { slot.palette.text = v; });
      bindPCol('cv-pgt', function (v) { slot.palette.glass_tint = hexToRgbStr(v); });
      var pf = document.getElementById('cv-pfont'); if (pf) pf.addEventListener('change', function () { slot.font_family = pf.value; saveLocal(); });
      [['cv-pop', 'glass_opacity', '%'], ['cv-pbl', 'glass_blur', 'px'], ['cv-prad', 'card_radius', 'px']].forEach(function (r) {
        var el = document.getElementById(r[0]);
        if (el) el.addEventListener('input', function () { slot[r[1]] = Number(el.value); el.nextElementSibling.textContent = el.value + r[2]; saveLocal(); });
      });
      document.getElementById('cv-preset').addEventListener('click', function () {
        var ov = getLocalOverride() || {}; delete ov[key];
        localStorage.setItem('cv_pub_appearance_override', JSON.stringify(ov));
        applyPublicTheme(pubEditMode); renderPubDrawer();
      });
    }
    draw();
  }

  function buildHeader() {
    if (document.getElementById('cv-pub-shell')) return;
    var container = document.querySelector('#inner_wrapper > .container') || document.querySelector('#inner_wrapper') || document.body;
    var adminHref = IS_LOCAL ? ('http://' + HOST + ':3006') : ADMIN_REMOTE_PRIMARY;
    var pubRouteHref = IS_LOCAL ? PUBLIC_REMOTE_PRIMARY : PUBLIC_LOCAL_URL;
    var pubRouteTitle = IS_LOCAL
      ? ('Switch to Remote HTTPS (' + PUBLIC_REMOTE_PRIMARY + ')')
      : ('Switch to Direct LAN (' + PUBLIC_LOCAL_URL + ')');
    var shell = document.createElement('div');
    shell.id = 'cv-pub-shell';
    shell.innerHTML =
      '<div class="cv-topbar cv-glass">' +
        '<div class="cv-brand-group"><span class="cv-brand">CASAVAULT</span><a class="cv-route-pill cv-route-switch" id="cv-pub-route-switch" href="' + pubRouteHref + '" title="' + pubRouteTitle + '">' + (IS_LOCAL ? 'LAN DIRECT' : 'HTTPS') + '</a></div>' +
        '<form class="cv-search-form" id="cv-pub-search"><input id="cv-pub-q" type="search" placeholder="Search Google…" autocomplete="off" /></form>' +
        '<div class="cv-clock-weather">' +
          '<div class="cv-clock"><span class="cv-time" id="cv-pub-time">--:--:--</span><span class="cv-date" id="cv-pub-date">---</span></div>' +
          '<div class="cv-weather" id="cv-pub-weather" title="Click to use browser location">⛅ --°C <small>Loading…</small></div>' +
        '</div>' +
        '<div class="cv-actions">' +
          '<button type="button" class="cv-btn" id="cv-pub-wp" title="Wallpaper & Theme">🎨</button>' +
          '<button type="button" class="cv-btn" id="cv-pub-theme">' + (getTheme() === 'light' ? '☾ Dark' : '☀ Light') + '</button>' +
          '<a class="cv-btn cv-btn-primary" href="' + adminHref + '" title="Admin Sign In">Admin</a>' +
        '</div>' +
      '</div>';

    container.insertBefore(shell, container.firstChild);

    var bd = document.createElement('div'); bd.id = 'cv-pub-backdrop'; document.body.appendChild(bd);
    var dr = document.createElement('aside'); dr.id = 'cv-pub-drawer';
    dr.innerHTML = '<div class="cv-drawer-head"><div class="cv-drawer-title">PUBLIC // APPEARANCE</div><button type="button" class="cv-btn" id="cv-pub-close">✕</button></div><div class="cv-drawer-body" id="cv-pub-drawer-body"></div>';
    document.body.appendChild(dr);

    document.getElementById('cv-pub-search').addEventListener('submit', function (e) {
      e.preventDefault();
      var q = document.getElementById('cv-pub-q').value.trim();
      if (!q) return;
      window.open('https://www.google.com/search?q=' + encodeURIComponent(q), '_blank', 'noopener');
      document.getElementById('cv-pub-q').value = '';
    });
    document.getElementById('cv-pub-theme').addEventListener('click', function () { applyPublicTheme(getTheme() === 'light' ? 'dark' : 'light'); });
    document.getElementById('cv-pub-weather').addEventListener('click', function () { loadWeather(true); });
    document.getElementById('cv-pub-wp').addEventListener('click', openPubDrawer);
    document.getElementById('cv-pub-close').addEventListener('click', closePubDrawer);
    bd.addEventListener('click', closePubDrawer);
  }

  function attachScopedObserver(container) {
    var obs = new MutationObserver(function () {
      var host = document.getElementById('layout-groups') || document.getElementById('services');
      if (host && obs._cvTarget !== host) {
        obs.disconnect();
        obs._cvTarget = host;
        obs.observe(host, { childList: true, subtree: true });
      }
      scheduleLinks();
    });
    var host = document.getElementById('layout-groups') || document.getElementById('services');
    if (host) {
      obs._cvTarget = host;
      obs.observe(host, { childList: true, subtree: true });
    } else if (container) {
      obs._cvTarget = container;
      obs.observe(container, { childList: true, subtree: false });
    }
  }

  function boot() {
    var ready = function () {
      ensureFontLoaded('mono');
      ensureFontLoaded('inter');
      if (document.visibilityState !== 'visible') document.documentElement.classList.add('cv-tab-hidden');
      buildHeader();
      applyPublicTheme(getTheme());
      rewriteLinks();
      startClock();
      loadWeather(false);
      (function syncPublicAppearance() {
        var applySynced = function (d) {
          if (!d) return;
          if (Array.isArray(d.urls)) {
            DUAL_URL_MAP = d.urls.filter(function (x) { return x && x.local && x.remote; });
            rewriteLinks();
          }
          if (d.public_dark || d.public_light) {
            window.__cvPublicAppearance = d;
            applyPublicTheme(getTheme());
          }
        };
        var fetchFrom = function (base) {
          return fetch(base + '/ctrl/public/appearance').then(function (r) {
            if (!r.ok) throw new Error('HTTP ' + r.status);
            return r.json();
          });
        };
        fetchFrom(CTRL_BASE).then(applySynced).catch(function () {
          if (!IS_LOCAL && CTRL_BASE !== ADMIN_REMOTE_FALLBACK) {
            fetchFrom(ADMIN_REMOTE_FALLBACK).then(function (d) {
              CTRL_BASE = ADMIN_REMOTE_FALLBACK;
              applySynced(d);
            }).catch(function () {});
          }
        });
      })();
      attachScopedObserver(document.querySelector('#inner_wrapper > .container') || document.body);
    };
    if (document.querySelector('#inner_wrapper > .container')) ready();
    else setTimeout(ready, 120);
  }

  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', boot);
  else boot();
})();
