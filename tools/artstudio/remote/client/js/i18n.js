(() => {
  "use strict";
  window.AegoRemote = window.AegoRemote || {};

  const I18N = {
    en: {
      pressure: "Pressure", linear: "Linear", soft: "Soft", firm: "Firm", follow: "Follow desktop", pin: "Pin this document",
      size: "Size", color: "Color", palette: "Palette", layers: "Layers", frames: "Frames", preview: "Preview",
      fill: "Fill", pen: "Pen", round: "Round", onion: "Onion", opacity: "Opacity", addFrame: "Frame",
      themeAuto: "Auto", themeDark: "Dark", themeLight: "Light",
      strokeBacklog: "Stroke cancelled while waiting for the desktop. Try again when the connection catches up.",
      connecting: "Connecting...", connected: "Connected", disconnected: "Disconnected", reconnecting: "Reconnecting...",
      revoked: "Desktop revoked access", server_restarted: "Desktop restarted. Scan the new pairing code.",
      notPaired: "Not paired", waitingDoc: "Waiting for document", recoveryPending: "Recovery pending in Editor",
      awaitApproval: "Waiting for approval in the desktop editor",
      scanQR: "Scan the QR code in Aego Editor to connect.",
      openDoc: "Open an Art Document (.aeart) in Aego Editor.",
      recoverMsg: "Recover or discard unsaved drawing in Aego Editor before editing.",
      pairFailed: "Pairing failed: "
    },
    ru: {
      pressure: "Нажим", linear: "Линейный", soft: "Мягкий", firm: "Жёсткий", follow: "Следовать за редактором", pin: "Закрепить документ",
      size: "Размер", color: "Цвет", palette: "Палитра", layers: "Слои", frames: "Кадры", preview: "Превью",
      fill: "Заливка", pen: "Перо", round: "Круглая", onion: "Калька", opacity: "Прозр.", addFrame: "Кадр",
      themeAuto: "Авто", themeDark: "Тёмная", themeLight: "Светлая",
      strokeBacklog: "Мазок отменён из-за задержки связи. Повторите его после восстановления соединения.",
      connecting: "Подключение...", connected: "Подключено", disconnected: "Отключено", reconnecting: "Переподключение...",
      revoked: "Редактор отозвал доступ", server_restarted: "Редактор перезапустился. Отсканируйте новый код подключения.",
      notPaired: "Не привязано", waitingDoc: "Ожидание документа", recoveryPending: "Ожидает восстановления в редакторе",
      awaitApproval: "Ожидание подтверждения в редакторе на компьютере",
      scanQR: "Отсканируйте QR-код в Aego Editor для подключения.",
      openDoc: "Откройте документ (.aeart) в Aego Editor.",
      recoverMsg: "Восстановите или отклоните несохранённый рисунок в Aego Editor перед редактированием.",
      pairFailed: "Ошибка подключения: "
    }
  };

  const sysLang = ((navigator.language || "en").toLowerCase().startsWith("ru")) ? "ru" : "en";
  let lang = localStorage.getItem("aego_remote_lang") || sysLang;
  if (!I18N[lang]) lang = "en";

  function tr(k) {
    return (I18N[lang] && I18N[lang][k]) || I18N.en[k] || k;
  }

  function getDeviceId() {
    let id = localStorage.getItem("aego_remote_device_id");
    if (!id) {
      id = "dev-" + Date.now().toString(36) + "-" + Math.random().toString(36).slice(2, 10);
      localStorage.setItem("aego_remote_device_id", id);
    }
    return id;
  }

  function initThemeAndLang(onLangApplied) {
    const qs = (id) => document.getElementById(id);
    const sysLight = window.matchMedia ? window.matchMedia("(prefers-color-scheme: light)") : { matches: false };
    let themePref = localStorage.getItem("aego_remote_theme") || "auto";
    if (!["auto", "dark", "light"].includes(themePref)) themePref = "auto";

    function applyTheme() {
      const resolved = themePref === "auto" ? (sysLight.matches ? "light" : "dark") : themePref;
      document.documentElement.dataset.theme = resolved;
      const sel = qs("theme-select");
      if (sel) sel.value = themePref;
    }
    if (sysLight.addEventListener) sysLight.addEventListener("change", () => { if (themePref === "auto") applyTheme(); });
    const themeSel = qs("theme-select");
    if (themeSel) themeSel.onchange = (e) => {
      themePref = e.target.value;
      localStorage.setItem("aego_remote_theme", themePref);
      applyTheme();
    };
    applyTheme();

    function applyLang() {
      document.documentElement.lang = lang;
      const btn = qs("btn-lang");
      if (btn) btn.textContent = lang.toUpperCase();
      document.querySelectorAll("[data-i18n]").forEach((el) => {
        el.textContent = tr(el.dataset.i18n);
      });
      if (onLangApplied) onLangApplied();
    }
    const langBtn = qs("btn-lang");
    if (langBtn) langBtn.onclick = () => {
      lang = lang === "ru" ? "en" : "ru";
      localStorage.setItem("aego_remote_lang", lang);
      applyLang();
    };
    applyLang();
  }


  function detectDeviceName() {
    const ua = navigator.userAgent || "";
    const isTouch = (navigator.maxTouchPoints || 0) > 1;
    const minSide = Math.min(window.screen ? window.screen.width : 0, window.screen ? window.screen.height : 0);

    if (/iPad/i.test(ua) || (/Macintosh/i.test(ua) && isTouch)) return "iPad";
    if (/iPhone/i.test(ua)) return "iPhone";
    if (/Android/i.test(ua)) {
      const m = ua.match(/Android[^;]*;\s*([^;)]+?)(?:\s+Build\/|\))/i);
      const model = m ? m[1].trim() : "";
      const form = /Mobile/i.test(ua) && minSide < 600 ? "Phone" : "Tablet";
      if (model && model !== "K" && !/^Linux/i.test(model)) {
        return `${model} (${form})`;
      }
      return `Android ${form}`;
    }
    if (/Windows/i.test(ua)) return "Windows PC";
    if (/Macintosh|Mac OS X/i.test(ua)) return "Mac";
    if (/CrOS/i.test(ua)) return "Chromebook";
    if (/Linux/i.test(ua)) return isTouch ? "Linux Tablet" : "Linux Desktop";
    return navigator.platform || "Remote Client";
  }

  window.AegoRemote.tr = tr;
  window.AegoRemote.detectDeviceName = detectDeviceName;
  window.AegoRemote.getDeviceId = getDeviceId;
  window.AegoRemote.initThemeAndLang = initThemeAndLang;
})();
