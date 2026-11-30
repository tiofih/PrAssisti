// Paginação por rolagem + memória de posição. Progressive enhancement: o pager
// abaixo continua funcionando sem JS (e é o fallback se o fetch falhar).
(() => {
  const grid = document.querySelector('.grid');
  const sentinel = document.getElementById('scroll-sentinel');
  if (!grid || !sentinel || !('IntersectionObserver' in window)) return;

  // Com rolagem funcionando, o pager só confunde: vira fallback invisível.
  const pager = document.querySelector('.pager');
  if (pager) pager.style.display = 'none';

  // O navegador também tenta restaurar sozinho; aqui a posição é controlada
  // pelo sessionStorage para casar com os filtros da URL.
  if ('scrollRestoration' in history) history.scrollRestoration = 'manual';

  const STORE = 'prassisti:scroll:';
  let restoring = false;
  let pending = null;

  function scrollKey() {
    const u = new URL(location.href);
    for (const k of ['page', 'fragment', 'flash', 'from', 'undo', 'kind', 'pos']) {
      u.searchParams.delete(k);
    }
    return STORE + u.pathname + u.search;
  }

  function save() {
    if (restoring) return;
    try {
      sessionStorage.setItem(scrollKey(), String(window.scrollY));
    } catch {
      // sessionStorage cheio/bloqueado: rolagem continua, só não lembra.
    }
  }

  function fallbackToPager() {
    if (pager) pager.style.display = '';
  }

  // pending serializa o carregamento: o observer e a restauração podem pedir
  // a próxima página ao mesmo tempo.
  async function loadNext() {
    if (pending) return pending;
    const next = sentinel.dataset.next;
    if (!next) return false;

    pending = (async () => {
      try {
        const url = new URL(next, location.origin);
        url.searchParams.set('fragment', '1');
        const res = await fetch(url, { credentials: 'same-origin' });
        if (!res.ok) {
          fallbackToPager();
          return false;
        }
        const doc = new DOMParser().parseFromString(await res.text(), 'text/html');
        for (const card of doc.querySelectorAll('.card')) grid.appendChild(card);
        const follow = doc.getElementById('scroll-sentinel');
        sentinel.dataset.next = follow ? follow.dataset.next : '';
        return true;
      } catch {
        // falhou: devolve o pager para não deixar o usuário sem caminho
        fallbackToPager();
        return false;
      }
    })();
    try {
      return await pending;
    } finally {
      pending = null;
    }
  }

  // Restaura só quando a volta veio do "voltar" do navegador ou de um
  // salvamento. Clicar em "Biblioteca" abre no topo, como se espera.
  const nav = performance.getEntriesByType && performance.getEntriesByType('navigation')[0];
  const cameFromSave = new URL(location.href).searchParams.has('flash');
  const cameFromBackLink = location.hash === '#restore';
  const restoreWanted = cameFromSave || cameFromBackLink || (nav && nav.type === 'back_forward');
  // O marcador limpa a URL; sem isso, um F5 restauraria de novo.
  if (cameFromBackLink) history.replaceState(null, '', location.pathname + location.search);
  let target = 0;
  if (restoreWanted) {
    try {
      target = Number(sessionStorage.getItem(scrollKey())) || 0;
    } catch {
      target = 0;
    }
  }

  async function restore() {
    if (target <= 0) return;
    restoring = true;
    // A primeira página pode não ser alta o bastante para o alvo: carrega
    // mais páginas até alcançar (ou até acabar a lista).
    for (let i = 0; i < 20; i++) {
      if (document.documentElement.scrollHeight >= target + window.innerHeight) break;
      if (!sentinel.dataset.next) break;
      if (!(await loadNext())) break;
    }
    window.scrollTo(0, target);
    restoring = false;
  }

  let ticking = false;
  window.addEventListener('scroll', () => {
    if (ticking) return;
    ticking = true;
    requestAnimationFrame(() => {
      ticking = false;
      save();
    });
  }, { passive: true });

  // pagehide cobre a navegação para a ficha; visibilitychange cobre o app
  // sendo trocado no Android antes do pagehide.
  window.addEventListener('pagehide', save);
  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState === 'hidden') save();
  });

  const io = new IntersectionObserver((entries) => {
    if (!entries.some((e) => e.isIntersecting)) return;
    if (!sentinel.dataset.next) {
      io.disconnect();
      return;
    }
    loadNext();
  }, { rootMargin: '600px 0px' });

  io.observe(sentinel);
  restore();
})();
