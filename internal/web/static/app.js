// app.js — carregado em toda página. Regra da CSP: nenhum script inline,
// então service worker e confirmações de ação destrutiva vivem aqui.

// PWA: registro do service worker.
if ('serviceWorker' in navigator) {
  navigator.serviceWorker.register('/sw.js');
}

// Confirmação declarativa: <form data-confirm="mensagem">. Substitui o
// onsubmit="return confirm(...)" que a CSP bloquearia.
document.addEventListener('submit', (event) => {
  const form = event.target;
  if (!(form instanceof HTMLFormElement)) return;
  const message = form.dataset.confirm;
  if (message && !window.confirm(message)) event.preventDefault();
});
