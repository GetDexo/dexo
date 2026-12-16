(function () {
  var theme;
  try {
    var saved = localStorage.getItem('dexo-theme');
    if (saved === 'light' || saved === 'dark') theme = saved;
  } catch (_) {}
  if (!theme) theme = window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
  document.documentElement.setAttribute('data-theme', theme);
})();
