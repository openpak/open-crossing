(function () {
  'use strict';
  document.addEventListener('click', function (ev) {
    var btn = ev.target.closest('[data-copy]');
    if (!btn || !navigator.clipboard) { return; }
    var text = btn.getAttribute('data-copy') || '';
    if (!text) { return; }
    var orig = btn.textContent;
    navigator.clipboard.writeText(text).then(function () {
      btn.textContent = 'Copied!';
      setTimeout(function () { btn.textContent = orig; }, 1600);
    }, function () {});
  });
})();
