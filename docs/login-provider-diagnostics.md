# Diagnóstico de login e Supabase Auth

O fluxo Web é formulário → `POST /api/auth/login` (Next/BFF) →
`POST /v1/auth/login` (Go). O BFF valida `SYSAP_WEB_ORIGIN` antes de chamar a API.
A mensagem Web de indisponibilidade é genérica para respostas diferentes de 401;
sozinha, ela não identifica a dependência que falhou.

A API valida o formato do identificador, a configuração, o limite de tentativas e
o estado local de perfil, organização e vínculo. Somente então consulta
`GET <Auth URL>/admin/users/<subject>` e envia a senha a
`POST <Auth URL>/token?grant_type=password`. Uma falha no GET administrativo
impede o POST de login; por isso, a ausência de um evento de login no Supabase
não prova que a senha foi recusada. Um bloqueio local também impede as duas chamadas.

## Respostas e diagnósticos

- Identificador inexistente, identidade local inelegível, bloqueio de tentativas
  e rejeição reconhecida de credenciais mantêm a resposta genérica 401.
- Configuração indisponível, falha no banco, rede/timeout, chave administrativa
  recusada, erro 5xx, limite do provedor ou resposta inesperada retornam 503.
- O log `login dependency unavailable` contém somente `request_id`, `stage`,
  `reason` e `provider_status`. Não registre corpo do provedor, URL de conexão,
  cabeçalhos, senha, chave, matrícula, e-mail ou tokens.
- `stage=configuration` indica que o login não tem dependências configuradas.
  `stage=admin_user` indica falha antes de enviar a senha. `stage=token` indica
  falha na troca de senha por sessão. As outras etapas indicam operação de banco.
- Uma falha operacional provoca rollback da reserva de tentativa. Senhas
  incorretas continuam contando; a correção não apaga, reinicia ou ignora um
  bloqueio já existente. O bloqueio conserva a política e a concorrência anteriores.

## Conferir o processo publicado

Consulte o ambiente do **processo Go que está rodando**, não apenas o Shell ou os
valores salvos no painel. Confira também o commit efetivamente implantado.
O inicializador `infra/render/start.mjs` passa as variáveis Auth para a API e
remove os segredos do ambiente do Next de propósito. A ausência dessas chaves
no Next é esperada; sua ausência no Go impede o login.

Verifique presença e correspondência de projeto, sem imprimir os valores secretos:

- `SYSAP_SUPABASE_AUTH_URL`: HTTPS, projeto esperado, caminho `/auth/v1`.
- `SYSAP_SUPABASE_SERVICE_ROLE_KEY`: chave administrativa aceita pelo endpoint
  de leitura `admin/users/<subject>`; conferir apenas os claims de uma chave JWT
  não verifica a assinatura, validade ou privilégios efetivos.
- `SYSAP_AUTH_JWT_ISSUER`, `SYSAP_AUTH_JWKS_URL` e audience: mesmo projeto Auth.
- `SYSAP_LOGIN_RATE_LIMIT_SECRET`: ao menos 32 bytes no login.
- `SYSAP_DATABASE_URL`: deve permitir a verificação `/readyz` da API; um processo
  iniciado e um `/healthz` saudável não comprovam conexão ao banco.

Uma consulta de leitura ao usuário administrativo testa alcance e aceitação da
chave sem enviar a senha, criar sessão ou consumir tentativas de login do SysAP.
Não siga redirects nem envie a chave para um host diferente do projeto esperado.
Não use login real repetidamente para diagnosticar rede ou configuração.

Se houver bloqueio, consulte a auditoria e o prazo de expiração por leitura.
Não modifique o contador, redefina senha ou recrie o owner. Confira o deploy e a
consulta administrativa antes de solicitar nova tentativa ao usuário.

## Verificação da correção

`password_provider_test.go` cobre falhas na consulta administrativa e no token,
rejeição de credenciais, transporte/configuração inválidos, respostas malformadas
e ausência de dados privados nos diagnósticos. `TestLoginIntegration` verifica
com PostgreSQL real que falhas do provedor retornam 503, não criam sessões, não
contam como senhas incorretas e não contornam bloqueios existentes. Os testes
anteriores preservam a limitação concorrente e a expiração.

Execute esses testes somente em ambiente comprovadamente descartável. O script
`python3 scripts/test-auth-isolated.py` prepara PostgreSQL e Supabase Auth
reais isolados e depois executa `go vet ./...` e `go test -p 1 -count=1 ./...`.
Ele não usa configuração de produção nem `.env.local` existente.

## Render Free sem Shell

`GET /api/health` retorna apenas revisão pública e os estados `api`, `database`
e `auth`, com 200 quando todos estão prontos ou 503 quando algum falha. Não aceita
senha, chave, tokens ou identificador de usuário. Não retorna dados de contas.
A revisão é o `RENDER_GIT_COMMIT` validado como SHA de 40 caracteres.

O BFF consulta a API interna. A verificação Auth usa a mesma configuração do
provedor de login para consultar uma página de um usuário em `admin/users`,
por GET. O corpo é descartado após conferir o formato; não há grant de senha,
criação de sessão, alteração de identidade nem consumo de tentativas de login.
O resultado é armazenado por um minuto na API, inclusive quando falha, e chamadas
concorrentes compartilham a consulta. Redirects são recusados pelo cliente Auth.

O log `auth provider readiness` inclui somente `ready`, `stage`, `reason` e
`provider_status`. Use os logs privados para distinguir configuração, rejeição
da chave e falha de transporte. O endpoint público fornece somente estados
gerais, nunca detalhes de configuração ou mensagens brutas do provedor.

## Certificados HTTPS na imagem de produção

O Go usa o armazenamento de confiança do sistema. Os certificados internos do
Node não substituem esse armazenamento para o binário Go. A imagem final slim
precisa de `/etc/ssl/certs/ca-certificates.crt`; sem ele, Auth e JWKS falham em TLS
antes que uma requisição HTTP alcance o Supabase. PostgreSQL pode continuar
pronto quando sua conexão usa TLS sem verificação de CA, portanto banco pronto
não exclui essa falha independente de HTTPS.

O Dockerfile copia o pacote de CAs do estágio Go para a imagem final. A CI da
imagem verifica a existência e o formato do certificado sem rede. A reprodução
externa, sem chave ou senha, falha na imagem base sem esse pacote e alcança o
endpoint HTTPS com ele. A verificação TLS permanece habilitada.
