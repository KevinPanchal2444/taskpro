// The choice of appearance. src/ui/Appearance.tsx writes it.
try {
  const chosen = localStorage.getItem('taskpro-appearance')
  if (chosen === 'light' || chosen === 'dark') document.documentElement.dataset.theme = chosen
} catch {
  // Without storage the page follows the system.
}
