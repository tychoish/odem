(function () {
  "use strict";

  var tg = window.Telegram && window.Telegram.WebApp ? window.Telegram.WebApp : null;

  function resolveInitData() {
    if (tg && tg.initData) {
      return tg.initData;
    }
    var params = new URLSearchParams(window.location.search);
    return params.get("initData") || "";
  }

  function showAlert(msg) {
    if (tg && typeof tg.showAlert === "function") {
      tg.showAlert(msg);
      return;
    }
    if (window.console && typeof window.console.warn === "function") {
      window.console.warn("[miniapp]", msg);
    }
  }

  if (tg) {
    if (typeof tg.ready === "function") {
      tg.ready();
    }
    if (typeof tg.expand === "function") {
      tg.expand();
    }
  }

  document.addEventListener("htmx:configRequest", function (evt) {
    var initData = resolveInitData();
    if (initData) {
      evt.detail.headers["X-Telegram-Init-Data"] = initData;
    }
  });

  document.addEventListener("htmx:responseError", function (evt) {
    var xhr = evt.detail && evt.detail.xhr;
    if (!xhr) {
      return;
    }
    if (xhr.status === 401 || xhr.status === 403) {
      showAlert("Session expired, reopen from bot");
    }
  });

  var mainBtnHandler = null;
  var backBtnHandler = null;

  window.OdemMiniapp = {
    getInitData: resolveInitData,
    showAlert: showAlert,
    setMainButton: function (text, onClick) {
      if (!tg || !tg.MainButton) {
        return;
      }
      if (mainBtnHandler && typeof tg.MainButton.offClick === "function") {
        tg.MainButton.offClick(mainBtnHandler);
      }
      mainBtnHandler = onClick || null;
      if (!text) {
        tg.MainButton.hide();
        return;
      }
      tg.MainButton.setText(text);
      if (mainBtnHandler && typeof tg.MainButton.onClick === "function") {
        tg.MainButton.onClick(mainBtnHandler);
      }
      tg.MainButton.show();
    },
    hideMainButton: function () {
      if (!tg || !tg.MainButton) {
        return;
      }
      if (mainBtnHandler && typeof tg.MainButton.offClick === "function") {
        tg.MainButton.offClick(mainBtnHandler);
        mainBtnHandler = null;
      }
      tg.MainButton.hide();
    },
    setBackButton: function (visible, onClick) {
      if (!tg || !tg.BackButton) {
        return;
      }
      if (backBtnHandler && typeof tg.BackButton.offClick === "function") {
        tg.BackButton.offClick(backBtnHandler);
      }
      backBtnHandler = onClick || null;
      if (!visible) {
        tg.BackButton.hide();
        return;
      }
      if (backBtnHandler && typeof tg.BackButton.onClick === "function") {
        tg.BackButton.onClick(backBtnHandler);
      }
      tg.BackButton.show();
    }
  };
})();
