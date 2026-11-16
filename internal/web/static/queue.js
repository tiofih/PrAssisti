// Reordenar arrastando. Progressive enhancement: as setas ↑↓ continuam
// funcionando (e são o único caminho no toque, onde HTML5 DnD não dispara).
(() => {
  const root = document.querySelector('.queue');
  const SAY = {
    saving: root?.dataset.saving || 'salvando…',
    saved: root?.dataset.saved || 'salvo',
    failed: root?.dataset.failed || 'falhou',
  };
  let dragged = null;

  for (const list of document.querySelectorAll('[data-queue-list]')) {
    const status = list.parentElement.querySelector('[data-status]');

    list.addEventListener('dragstart', (e) => {
      const grip = e.target.closest('.queue__grip');
      if (!grip) return;
      dragged = grip.closest('.queue__row');
      dragged.classList.add('is-dragging');
      e.dataTransfer.effectAllowed = 'move';
      e.dataTransfer.setData('text/plain', dragged.dataset.movieId);
    });

    list.addEventListener('dragend', () => {
      if (!dragged) return;
      dragged.classList.remove('is-dragging');
      dragged = null;
      save(list, status);
    });

    list.addEventListener('dragover', (e) => {
      if (!dragged || dragged.parentElement !== list) return;
      e.preventDefault();
      const over = e.target.closest('.queue__row');
      if (!over || over === dragged) return;
      const box = over.getBoundingClientRect();
      const after = e.clientY > box.top + box.height / 2;
      over.parentElement.insertBefore(dragged, after ? over.nextSibling : over);
    });
  }

  function save(list, status) {
    const ids = [...list.querySelectorAll('.queue__row')].map((r) => r.dataset.movieId);
    const body = new URLSearchParams({ kind: list.dataset.kind, ids: ids.join(',') });
    if (status) status.textContent = SAY.saving;
    fetch('/queue/reorder', {
      method: 'POST',
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
      body,
    }).then((res) => {
      if (status) status.textContent = res.ok ? SAY.saved : SAY.failed;
    }).catch(() => {
      if (status) status.textContent = SAY.failed;
    });
  }
})();
