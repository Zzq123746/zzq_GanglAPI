// Set the saved theme before styles load; new visitors start in dark mode.
(function () {
  var theme = 'dark'
  try { if (localStorage.getItem('theme') === 'light') theme = 'light' } catch (_) { /* Use the default when storage is blocked. */ }
  document.documentElement.classList.toggle('dark', theme === 'dark')
  document.documentElement.dataset.theme = theme
  document.documentElement.style.colorScheme = theme
})()
