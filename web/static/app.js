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

  // Аватар: картинка уменьшается в браузере до 256×256 (центральный квадрат) и уходит на сервер
  // маленьким JPEG — даже фото с телефона на 10 МБ загружается мгновенно. Браузер сам учитывает
  // поворот фото из EXIF и умеет форматы, которых нет на сервере (WebP, часто HEIC).
  // Если что-то не поддерживается — обычная отправка формы, сервер справится сам.
  var AVATAR = 256;
  function shrinkImage(file) {
    if (!window.createImageBitmap || !HTMLCanvasElement.prototype.toBlob) return Promise.reject();
    return createImageBitmap(file).then(function (bmp) {
      var side = Math.min(bmp.width, bmp.height);
      var canvas = document.createElement("canvas");
      canvas.width = canvas.height = AVATAR;
      var ctx = canvas.getContext("2d");
      ctx.fillStyle = "#fff"; // фон под прозрачные PNG
      ctx.fillRect(0, 0, AVATAR, AVATAR);
      ctx.imageSmoothingQuality = "high";
      ctx.drawImage(bmp, (bmp.width - side) / 2, (bmp.height - side) / 2, side, side, 0, 0, AVATAR, AVATAR);
      if (bmp.close) bmp.close();
      return new Promise(function (resolve, reject) {
        canvas.toBlob(function (b) { b ? resolve(b) : reject(); }, "image/jpeg", 0.9);
      });
    });
  }

  function setupAvatar(root) {
    root.querySelectorAll("form[data-avatar-form]").forEach(function (form) {
      var input = form.querySelector("[data-avatar-input]");
      var submit = form.querySelector("[data-avatar-submit]");
      var errBox = document.querySelector("[data-avatar-error]");
      if (!input || !window.fetch || !window.FormData) return;
      if (submit) submit.hidden = true; // с JS загружаем сразу после выбора файла
      var label = input.closest("label");
      var showError = function (msg) {
        if (!errBox) return alert(msg);
        errBox.textContent = msg;
        errBox.hidden = false;
      };
      input.addEventListener("change", function () {
        var file = input.files && input.files[0];
        if (!file) return;
        if (errBox) errBox.hidden = true;
        if (label) label.classList.add("opacity-60", "pointer-events-none");
        var send = function (blob, name) {
          var fd = new FormData();
          fd.append("avatar", blob, name);
          return fetch(form.action + "?js=1", { method: "POST", body: fd, credentials: "same-origin" });
        };
        shrinkImage(file)
          .then(function (blob) { return send(blob, "avatar.jpg"); }, function () { return send(file, file.name); })
          .then(function (res) {
            if (res.ok) { location.reload(); return; }
            return res.text().then(function (t) {
              var err = new Error(t || "Не удалось загрузить аватар");
              err.fromServer = true;
              throw err;
            });
          })
          .catch(function (e) {
            showError(e && e.fromServer ? e.message : "Не удалось загрузить аватар — проверь интернет и попробуй ещё раз");
            input.value = "";
            if (label) label.classList.remove("opacity-60", "pointer-events-none");
          });
      });
    });
  }

  document.addEventListener("DOMContentLoaded", function () {
    renderMath(document.body);
    setupPreview(document);
    setupCopy(document);
    setupSelection(document);
    setupBusyForms(document);
    setupAvatar(document);
  });

  // После HTMX-подмены — рендерим формулы в новом фрагменте.
  document.addEventListener("htmx:afterSwap", function (e) { renderMath(e.target); });
})();
