(function () {
  'use strict';
  document.addEventListener('click', function (ev) {
    var btn = ev.target.closest('[data-copy]');
    if (!btn) { return; }
    if (btn.closest('a')) {
      ev.preventDefault();
      ev.stopPropagation();
    }
    var text = btn.getAttribute('data-copy') || '';
    if (!text) { return; }
    var done = function () {
      var orig = btn.getAttribute('data-copy-label') || btn.textContent;
      btn.setAttribute('data-copy-label', orig);
      btn.textContent = 'Copied!';
      btn.classList.add('is-copied');
      clearTimeout(btn._copyTimer);
      btn._copyTimer = setTimeout(function () {
        btn.textContent = orig;
        btn.classList.remove('is-copied');
      }, 1500);
    };
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(done, function () {});
    }
  });
})();
