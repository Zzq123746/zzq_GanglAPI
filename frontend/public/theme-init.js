// Apply only GanglAPI's manual preference before styles load. A legacy generic
// "theme=light" value is not treated as a new, explicit choice for this site.
(function () {
  var theme = 'dark'
  try { if (localStorage.getItem('ganglapi.theme.preference') === 'light') theme = 'light' } catch (_) { /* Use the default when storage is blocked. */ }
  document.documentElement.classList.toggle('dark', theme === 'dark')
  document.documentElement.dataset.theme = theme
  document.documentElement.style.colorScheme = theme
})()
