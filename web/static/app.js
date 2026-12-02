// BMath — небольшой клиентский код. Основная логика на сервере, здесь только удобства.
(function () {
  "use strict";

  // Формулы KaTeX: $...$ (в строке) и $$...$$ (блоком).
  function renderMath(root) {
    if (typeof window.renderMathInElement !== "function") return;
    window.renderMathInElement(root || document.body, {
      delimiters: [
        { left: "$$", right: "$$", display: true },
        { left: "$", right: "$", display: false },
      ],
      ignoredTags: ["script", "noscript", "style", "textarea", "pre", "code", "input"],
      throwOnError: false,
    });
  }

  // Копирование текста: <button data-copy="#id">
  function setupCopy(root) {
    root.querySelectorAll("[data-copy]").forEach(function (btn) {
      btn.addEventListener("click", function () {
        var src = document.querySelector(btn.getAttribute("data-copy"));
        if (!src) return;
        var text = src.value || src.textContent;
        var done = function () {
          var old = btn.textContent;
          btn.textContent = "✓ Скопировано";
          setTimeout(function () { btn.textContent = old; }, 1500);
        };
        if (navigator.clipboard && window.isSecureContext) {
          navigator.clipboard.writeText(text).then(done);
        } else { // http без localhost — старый способ
          src.classList.remove("sr-only");
          src.select();
          document.execCommand("copy");
          src.classList.add("sr-only");
          done();
        }
      });
    });
  }

  // Чекбоксы «выбрать всех» в таблицах + включение кнопки, когда что-то выбрано.
  function setupSelection(root) {
    var all = root.querySelector("[data-select-all]");
    var items = root.querySelectorAll("[data-select-item]");
    var btns = root.querySelectorAll("[data-needs-selection]");
    if (!items.length) return;
    var update = function () {
      var n = 0;
      items.forEach(function (i) { if (i.checked) n++; });
      btns.forEach(function (b) { b.disabled = n === 0; });
      if (all) {
        all.checked = n === items.length;
        all.indeterminate = n > 0 && n < items.length;
      }
    };
    if (all) all.addEventListener("change", function () {
      items.forEach(function (i) { i.checked = all.checked; });
      update();
    });
    items.forEach(function (i) { i.addEventListener("change", update); });
    update();
  }

  // Блокируем кнопку на время долгой отправки (создание учеников списком).
  function setupBusyForms(root) {
    root.querySelectorAll("form[data-busy-on-submit]").forEach(function (f) {
      f.addEventListener("submit", function () {
        var b = f.querySelector("button:not([type=button])");
        if (b) { b.disabled = true; b.textContent = "Создаём…"; }
      });
    });
  }

  // Живое превью условия: <textarea data-preview="#target">. Рендер в браузере, без запросов к серверу.
  function setupPreview(root) {
    root.querySelectorAll("textarea[data-preview]").forEach(function (src) {
      var target = document.querySelector(src.getAttribute("data-preview"));
      if (!target) return;
      var timer;
      var update = function () {
        target.textContent = src.value;
        renderMath(target);
      };
      src.addEventListener("input", function () {
        clearTimeout(timer);
        timer = setTimeout(update, 150);
      });
    });
  }

  document.addEventListener("DOMContentLoaded", function () {
    renderMath(document.body);
    setupPreview(document);
    setupCopy(document);
    setupSelection(document);
    setupBusyForms(document);
  });

  // После HTMX-подмены — рендерим формулы в новом фрагменте.
  document.addEventListener("htmx:afterSwap", function (e) { renderMath(e.target); });
})();
