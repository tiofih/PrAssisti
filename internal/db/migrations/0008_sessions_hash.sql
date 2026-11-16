-- Token de sessão deixa de ser gravado em texto puro: a coluna passa a
-- guardar o SHA-256 (hex) do token. Sessões já abertas são convertidas aqui,
-- então ninguém cai no login por causa da migração.
UPDATE sessions SET token = encode(sha256(token::bytea), 'hex');
