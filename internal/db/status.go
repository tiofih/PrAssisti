package db

// StatusExpr é o status efetivo de uma obra na visão do usuário, para uso em
// SQL. O status explícito manda, exceto 'planned': aí o progresso dos
// episódios decide, para série com episódio assistido entrar em
// "assistindo"/"assistidos" sozinha. 'dropped' é explícito e nunca é
// sobrescrito pelo derivado. Espera os aliases m (movies) e um (user_movies).
//
// Vive aqui, e não no catalog, porque catalog e vault precisam da mesma
// expressão — e o vault já é importado pelos testes do catalog.
const StatusExpr = `CASE
       WHEN um.status IN ('watched', 'watching', 'dropped') THEN um.status
       WHEN NOT EXISTS (SELECT 1 FROM user_episodes ue
                         WHERE ue.user_id = um.user_id AND ue.series_id = m.id
                           AND ue.watched_at IS NOT NULL)
         THEN COALESCE(um.status, '')
       WHEN EXISTS (SELECT 1 FROM episodes ep
                     WHERE ep.series_id = m.id
                       AND NOT EXISTS (SELECT 1 FROM user_episodes uw
                                        WHERE uw.user_id = um.user_id
                                          AND uw.series_id = ep.series_id
                                          AND uw.season = ep.season
                                          AND uw.number = ep.number
                                          AND uw.watched_at IS NOT NULL))
         THEN 'watching'
       ELSE 'watched'
     END`
