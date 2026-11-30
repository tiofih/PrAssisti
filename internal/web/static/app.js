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

// Salvar estado sem empilhar a ficha no histórico: o POST+303 vira a
// listagem, e o "voltar" do Android deixa de recair na mesma página.
document.addEventListener('submit', async (event) => {
  const form = event.target;
  if (!(form instanceof HTMLFormElement) || event.defaultPrevented) return;
  if (!form.hasAttribute('data-replace-history')) return;
  if (!window.fetch || !form.checkValidity()) return;

  event.preventDefault();
  try {
    // URLSearchParams, não FormData: o servidor lê urlencoded no ParseForm.
    // FormData vira multipart e os campos chegavam vazios (status virava
    // planned, nota/resenha se perdiam).
    const body = new URLSearchParams(new FormData(form));
    const res = await fetch(form.action, {
      method: 'POST',
      body,
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    });
    if (!res.ok) {
      // Erro de validação: mostra a resposta do servidor sem reenviar.
      document.open();
      document.write(await res.text());
      document.close();
      return;
    }
    if (res.redirected) {
      location.replace(res.url);
      return;
    }
    location.reload();
  } catch {
    window.alert(form.dataset.error || 'Erro ao salvar');
  }
});
