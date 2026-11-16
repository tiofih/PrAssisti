// Marcar episódio sem recarregar: sem isso o POST recarrega a página, fecha as
// temporadas abertas e joga o scroll para o topo.
(() => {
  const progress = document.querySelector('.series-progress');
  if (!progress) return;

  const bar = progress.querySelector('.series-progress__bar > span');
  const barBox = progress.querySelector('.series-progress__bar');
  const label = progress.querySelector('.series-progress__label');
  const episodesWord = progress.dataset.episodesWord || 'episódios';
  const nextWord = progress.dataset.nextWord || 'próximo';
  const progressLabel = progress.dataset.progressLabel || 'Progresso';

  function refresh() {
    const toggles = [...document.querySelectorAll('.episode__toggle')];
    const watched = toggles.filter((b) => b.classList.contains('is-on')).length;
    const total = toggles.length;
    const pct = total > 0 && watched > 0 ? Math.ceil((watched * 100) / total) : 0;
    bar.style.width = pct + '%';
    barBox.setAttribute('aria-label', progressLabel + ' ' + watched + '/' + total);

    const next = document.querySelector('.episode:not(.is-watched)');
    let text = watched + '/' + total + ' ' + episodesWord;
    if (next) {
      const name = next.querySelector('.episode__name')?.textContent?.trim() || '';
      text += ' · ' + nextWord + ' T' + next.dataset.season + 'E' + next.dataset.number;
      if (name) text += ' — ' + name;
    }
    label.textContent = text;
  }

  // Temporada inteira: um POST, todos os botões da temporada na tela.
  for (const form of document.querySelectorAll('.season-form')) {
    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      const details = form.closest('.season');
      const watching = form.querySelector('input[name="watched"]').value === '1';
      try {
        const res = await fetch(form.action, {
          method: 'POST',
          body: new URLSearchParams(new FormData(form)),
          credentials: 'same-origin',
          headers: { 'X-Partial': '1', 'Content-Type': 'application/x-www-form-urlencoded' },
        });
        if (!res.ok) {
          form.submit();
          return;
        }
        for (const btn of details.querySelectorAll('.episode__toggle')) {
          btn.classList.toggle('is-on', watching);
          btn.textContent = watching ? '✓' : '○';
          btn.closest('.episode').classList.toggle('is-watched', watching);
          btn.closest('form').querySelector('input[name="watched"]').value = watching ? '0' : '1';
        }
        form.querySelector('input[name="watched"]').value = watching ? '0' : '1';
        const action = form.querySelector('button');
        action.textContent = watching ? action.dataset.unwatch : action.dataset.watch;
        refresh();
      } catch {
        form.submit();
      }
    });
  }

  for (const form of document.querySelectorAll('.ep-form')) {
    form.addEventListener('submit', async (e) => {
      e.preventDefault();
      const button = form.querySelector('.episode__toggle');
      const row = form.closest('.episode');
      const body = new URLSearchParams(new FormData(form));
      try {
        const res = await fetch(form.action, {
          method: 'POST',
          body,
          credentials: 'same-origin',
          headers: { 'X-Partial': '1', 'Content-Type': 'application/x-www-form-urlencoded' },
        });
        if (!res.ok) {
          form.submit(); // devolve o caminho tradicional
          return;
        }
        const on = !button.classList.contains('is-on');
        button.classList.toggle('is-on', on);
        button.textContent = on ? '✓' : '○';
        row.classList.toggle('is-watched', on);
        // próximo clique inverte
        form.querySelector('input[name="watched"]').value = on ? '0' : '1';
        refresh();
      } catch {
        form.submit();
      }
    });
  }
})();
