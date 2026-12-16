(function () {
  var button = document.querySelector('[data-theme-toggle]');
  if (!button) return;
  var media = window.matchMedia('(prefers-color-scheme: dark)');
  function storedTheme() {
    try { return localStorage.getItem('dexo-theme'); } catch (_) { return null; }
  }
  function paint(theme) {
    document.documentElement.setAttribute('data-theme', theme);
    var icon = theme === 'dark' ? '/assets/dexo-icon-dark.png' : '/assets/dexo-icon.png';
    document.querySelectorAll('.brand img').forEach(function (image) { image.src = icon; });
    var favicon = document.querySelector('link[rel="icon"]');
    if (favicon) favicon.href = icon;
    var themeColor = document.querySelector('meta[name="theme-color"]');
    if (themeColor) themeColor.setAttribute('content', theme === 'dark' ? '#1a1a18' : '#f9f9f7');
    button.setAttribute('aria-pressed', theme === 'dark' ? 'true' : 'false');
    button.setAttribute('aria-label', theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme');
    var symbol = button.querySelector('[data-theme-symbol]');
    if (symbol) symbol.textContent = theme === 'dark' ? '☀' : '☾';
    var word = button.querySelector('[data-theme-word]');
    if (word) word.textContent = theme === 'dark' ? 'Light' : 'Dark';
  }
  paint(document.documentElement.getAttribute('data-theme') || (media.matches ? 'dark' : 'light'));
  button.addEventListener('click', function () {
    var next = document.documentElement.getAttribute('data-theme') === 'dark' ? 'light' : 'dark';
    try { localStorage.setItem('dexo-theme', next); } catch (_) {}
    paint(next);
  });
  media.addEventListener('change', function (event) {
    if (storedTheme() !== 'dark' && storedTheme() !== 'light') paint(event.matches ? 'dark' : 'light');
  });
  var mobile = document.querySelector('.mobile-nav');
  if (mobile) {
    mobile.addEventListener('keydown', function (event) { if (event.key === 'Escape') mobile.open = false; });
    mobile.querySelectorAll('a').forEach(function (link) { link.addEventListener('click', function () { mobile.open = false; }); });
  }
})();
