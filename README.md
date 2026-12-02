# SysAP

Sistema da Artur Performance para organizar a rotina da academia, com acesso administrativo e áreas para atletas e responsáveis.

**Acesso Web:** [sysap.onrender.com/login](https://sysap.onrender.com/login)

O serviço está em implantação e as jornadas completas ainda precisam de homologação no ambiente publicado. A criação do primeiro administrador em produção depende de um procedimento próprio: o bootstrap existente é limitado ao ambiente local. A disponibilidade do plano gratuito também depende dos limites dos provedores.

## O que há no projeto

- Cadastro e acesso de atletas, responsáveis e equipe, com autenticação e MFA administrativo.
- Turmas, rotina semanal, calendário, chamada e frequência.
- Mensalidades com registro manual de pagamentos e avisos internos.
- Avaliações e comentários individuais sobre treinos.

A presença de uma funcionalidade no código não confirma sua homologação em produção. Consulte o [mapa de arquitetura](docs/architecture.md) e o [contrato da API](contracts/openapi/openapi.yaml) para detalhes e limitações.

## Organização

| Caminho | Conteúdo |
| --- | --- |
| `apps/web/` | Aplicação Web Next.js e rotas BFF. |
| `apps/api/` | API Go e regras de negócio. |
| `apps/mobile/` | Projeto mobile Flutter. |
| `contracts/openapi/` | Contrato HTTP da API. |
| `infra/supabase/` | Configuração local e migrations. |
| `infra/render/` | Imagem e inicialização do serviço Web e API. |
| `docs/` | Arquitetura, planejamento e política de testes. |
| `scripts/` | Comandos de desenvolvimento e verificações. |

## Desenvolvimento local

Requisitos previstos pelo projeto: Node.js 24.18.0, pnpm 11.15.1, Go 1.26.5 e Docker com Compose.

```sh
pnpm install --frozen-lockfile --ignore-scripts
pnpm dev
```

A configuração local é gerenciada pelos scripts do repositório; `.env.example` documenta nomes e exemplos sem credenciais. Consulte a [política de testes](docs/testing-policy.md) antes de executar comandos que iniciam serviços ou alteram banco. **Não execute `pnpm db:reset` em um banco com dados que precisem ser preservados.**

O provisionamento local de um owner de teste usa `pnpm bootstrap:owner`. Esse comando não provisiona o primeiro administrador remoto.

## Verificações

```sh
pnpm check:api
pnpm check:web
pnpm openapi:lint
```

Testes que precisam de PostgreSQL e Auth devem usar ambientes descartáveis, com isolamento comprovado. Um teste pulado não comprova o comportamento. Consulte [docs/testing-policy.md](docs/testing-policy.md) antes de rodar integrações.

## Configuração e segredos

Arquivos `.env` reais, senhas, códigos, chaves do Supabase e URLs de conexão com credenciais não devem ser enviados ao Git. O `.gitignore` ajuda a proteger arquivos locais, mas não substitui a revisão do conteúdo antes de versionar.

Para o Render, o inicializador em [`infra/render/start.mjs`](infra/render/start.mjs) lista as variáveis obrigatórias. Configure segredos apenas no painel do serviço e use a origem HTTPS real em `SYSAP_WEB_ORIGIN`. O serviço publicado usa Web e API na mesma imagem; o banco e a autenticação são providos pelo Supabase.
