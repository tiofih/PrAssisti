// Paginação por rolagem. Progressive enhancement: o pager abaixo continua
// funcionando sem JS (e é o fallback se o fetch falhar).
(() => {
  const grid = document.querySelector('.grid');
  const sentinel = document.getElementById('scroll-sentinel');
  if (!grid || !sentinel || !('IntersectionObserver' in window)) return;

  // Com rolagem funcionando, o pager só confunde: vira fallback invisível.
  const pager = document.querySelector('.pager');
  if (pager) pager.style.display = 'none';

  let busy = false;

  function fallbackToPager() {
    if (pager) pager.style.display = '';
  }

  async function loadNext() {
    const next = sentinel.dataset.next;
    if (!next || busy) return;
    busy = true;
    try {
      const url = new URL(next, location.origin);
      url.searchParams.set('fragment', '1');
      const res = await fetch(url, { credentials: 'same-origin' });
      if (!res.ok) {
        fallbackToPager();
        return;
      }
      const doc = new DOMParser().parseFromString(await res.text(), 'text/html');
      for (const card of doc.querySelectorAll('.card')) grid.appendChild(card);
      const follow = doc.getElementById('scroll-sentinel');
      sentinel.dataset.next = follow ? follow.dataset.next : '';
    } catch {
      // falhou: devolve o pager para não deixar o usuário sem caminho
      fallbackToPager();
    } finally {
      busy = false;
    }
  }

  const io = new IntersectionObserver((entries) => {
    if (!entries.some((e) => e.isIntersecting)) return;
    if (!sentinel.dataset.next) {
      io.disconnect();
      return;
    }
    loadNext();
  }, { rootMargin: '600px 0px' });

  io.observe(sentinel);
})();
