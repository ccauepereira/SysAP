# Avisos gerais: integração e evidências

O fluxo está registrado na API Go, no BFF Web e no OpenAPI. A migration
`20261103010000_general_notices.sql` faz parte da cadeia atual. Nesta revisão,
a cadeia completa foi aplicada do zero em uma stack Docker descartável com
identificador, portas e volume próprios; `supabase db lint --local --schema app
--fail-on error` terminou sem erros. Isso não substitui os testes específicos
de persistência nem a homologação manual no navegador.

## API

Após middleware de autenticação, registrar `NewGeneralNoticesAdminHandler(pool)`
para `GET` e `POST /v1/organizations/{organization_id}/general-notices` e
`PUT /v1/organizations/{organization_id}/general-notices/{notice_id}`. Registrar
`NewGeneralNoticesAthleteHandler(pool)` para `GET /v1/athlete/general-notices`.
Todas recebem `X-Organization-ID`; o contexto é validado contra o vínculo ativo
da identidade autenticada. O atleta não fornece ID de atleta ou lista de turmas;
RLS usa o sujeito autenticado, matrícula ativa e vínculos atuais. O cabeçalho é
um seletor de organização autorizado, não prova de identidade. Caso uma sessão
tenha várias organizações, a integração deve selecionar uma organização vinculada
à sessão no servidor. A API verifica organização ativa e perfil ativado.

GET retorna `{ "items": [...] }`; cada item tem `id`, `training_group_id`
(UUID ou null para toda a organização), `title`, `body`, `status`, `created_at`
e `updated_at` (UTC ISO 8601). Admin vê todos os estados; atleta vê apenas
publicados direcionados a ele. POST recebe título, corpo, turma/null e status
`draft`; retorna 201 e o item. PUT substitui esses campos e retorna 200 e o item.
Rascunho pode ser publicado ou arquivado; publicado pode ser editado ou
arquivado; arquivado é terminal. Apenas turmas ativas da mesma organização podem
ser selecionadas para novos avisos e edições; o arquivamento também admite uma
turma já arquivada. Campos desconhecidos, vazios, maiores que 120/4000 caracteres
ou status inválidos são rejeitados. 400 significa entrada inválida, 403 acesso
negado, 404 aviso inexistente ou transição indisponível e 503 falha de serviço.
Todas as operações administrativas requerem owner e AAL2. Erros usam o formato
existente da API; nenhuma operação envia mensagens externas.

## Web e validação pendente

O BFF e a página administrativa já existem em
`apps/web/src/app/api/admin/general-notices/` e
`apps/web/src/app/(protected)/admin/avisos/`. A área do atleta consome a rota
autenticada sem receber ID de atleta do navegador; avisos gerais são distintos
dos avisos ligados a ocorrências de treino. O OpenAPI declara as rotas como
implementadas.

O histórico registra o estado novo e o autor em cada insert/update na mesma
transação. O rollback requer preservar previamente os dados e destrói o
histórico. `TestGeneralNoticesPostgresIntegration` passou em PostgreSQL
descartável com volume próprio e fixtures sintéticas, cobrindo persistência,
RLS e isolamento no alcance do teste. Ele não usa GoTrue/Auth real nem comprova
AAL2 real. Também não foi feita homologação manual no navegador nesta revisão.
Antes de usar com dados reais, validar HTTP/Web e autorização com sessões/Auth
reais; conferir os casos negativos de organização, atleta removido, status
arquivado, AAL1 e concorrência no alcance dos testes existentes.
