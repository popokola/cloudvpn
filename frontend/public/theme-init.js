(() => {
  let theme = 'system';
  try {
    const saved = localStorage.getItem('cloudvpn:theme');
    if (saved === 'light' || saved === 'dark') theme = saved;
  } catch {
    // The system preference still works when storage is disabled.
  }
  const dark = theme === 'dark' || (theme === 'system' && matchMedia('(prefers-color-scheme: dark)').matches);
  document.documentElement.dataset.theme = dark ? 'dark' : 'light';
})();
