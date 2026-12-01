# Mapa técnico e decisões atuais

Este mapa orienta a investigação; não substitui o contrato, as migrations ou
o código afetado. As regras gerais e a precedência documental estão em
[AGENTS.md](../AGENTS.md); a seleção de verificações e as condições de
isolamento estão em [testing-policy.md](testing-policy.md).

O mapa foi consolidado da estrutura versionada, do AGENTS e das orientações
locais ignoradas examinadas no diagnóstico 0A. Os documentos históricos daquela
cópia não foram importados integralmente e não devem ser presumidos em clones.

## Onde começar

| Tarefa | Entradas para investigação |
| --- | --- |
| Identidade, acesso, convite ou ativação | `apps/api/internal/identity/`, `apps/api/internal/platform/auth/`, `apps/api/internal/platform/authorization/` e `contracts/openapi/openapi.yaml` |
| Turmas e operação | `apps/api/internal/academy/`, handlers relacionados em `apps/api/internal/identity/` e as migrations afetadas |
| Painel administrativo Web | `apps/web/src/app/`, `apps/web/src/features/`, `apps/web/src/components/` e `apps/web/src/app/api/` (BFF) |
| Área do atleta | `apps/web/src/app/(protected)/atleta/`, `apps/api/internal/identity/athlete_self.go` e o contrato correspondente |
| Aplicativo mobile | A pasta `apps/mobile/` ainda não existe nesta árvore; não presumir implementação Flutter. |
| Banco, isolamento e RLS | `infra/supabase/config.toml`, `infra/supabase/migrations/` e testes em `apps/api/internal/` |
| Testes e CI | `scripts/`, `apps/web/src/` (`*.test.ts` e `*.test.tsx`), `apps/api/` (`*_test.go`), `apps/mobile/test/` e `.github/workflows/` |
| Identidade visual | `assets/brand/README.md` e os estilos e componentes existentes em `apps/web/src/` |

Confirme primeiro o ponto de entrada e os critérios da tarefa. Quando a mudança
cruzar fronteiras, siga produtores, consumidores, OpenAPI, migrations,
autorização e testes afetados. A Web e o mobile não acessam tabelas de negócio
diretamente; a API Go é a autoridade de regras e autorização. O Supabase Auth
gerencia identidade e sessões; um JWT válido não substitui as verificações
atuais de sessão, organização e papel na API.

Decisões de identidade e sessão: Web e mobile não chamam Supabase Auth
diretamente; a autenticação passa pela API Go. A Web usa o BFF e cookies
`HttpOnly` para a sessão; o mobile usa armazenamento seguro da plataforma.
Tokens não devem ser armazenados em `localStorage`. Essas são diretrizes
arquiteturais: confirme o comportamento do fluxo afetado no código e nos testes,
sem presumir que toda a experiência mobile esteja concluída.

O registro histórico `docs/security/accepted-risks.md` não está disponível
nesta árvore e não foi importado porque contém dados pessoais. A exceção
temporária expirada de `braces` foi removida do auditor; qualquer advisory
voltou a bloquear a verificação. A auditoria atual não encontrou
vulnerabilidades.

## Produto e evidências

- O usuário relatou homologação manual do fluxo principal da Fase 1. A
  recuperação presencial de senha ainda aguarda confirmação manual; testes
  integrados específicos devem ser identificados pelo ambiente e pelo resultado.
- O painel administrativo Web já existe. A árvore atual também contém
  implementações Web/API para turmas, agenda, presença, experiência do atleta,
  financeiro básico, avaliações e responsáveis. A presença do código e dos
  testes não comprova homologação manual, navegador em produção nem cobertura
  integrada de todos esses fluxos.
- A Fase 2 inclui operação da academia, experiência do atleta e financeiro
  básico, incluindo mensalidades e avisos. O documento histórico de planejamento
  E1–E8 não está disponível nesta árvore; valide escopo e estado pelo código,
  contratos, migrations e decisões atuais, sem presumir conteúdo ausente.
- A Fase 3 amplia o financeiro conforme decisões posteriores. Desempenho
  esportivo avançado, GPS e integrações de dispositivos permanecem posteriores.
- A ativação admite código presencial ou um canal disponível; o MFA
  administrativo permanece separado e obrigatório nas operações aplicáveis.
- Decisão de produto: atleta com menos de 15 anos deve estar vinculado a pelo
  menos um responsável; a matrícula continua individual do atleta. A árvore
  contém fluxo de convite, ativação e vínculo de responsáveis, cuja implantação
  e homologação real ainda dependem de ambiente de produção identificado.

Documentos e ADRs de numeração ou fluxos anteriores são históricos: confirme
sua aplicabilidade com as decisões atuais e o código. Uma homologação relatada,
um teste com fake, PostgreSQL real, Auth real, HTTP e navegador são evidências
distintas; nenhuma delas prova automaticamente as demais.

### Regras da implementação em preparação

- Frequência distingue chamada não registrada de falta e conserva versões e
  autor das alterações. Quando não for possível comprovar o vínculo ou o
  horário histórico, não se presume elegibilidade. A abertura antes do início
  do treino é recusada; alterações posteriores de ocorrências com chamada
  aberta podem ser bloqueadas para preservar o histórico.
- O financeiro registra valores em centavos inteiros e pagamento manual integral.
  Até existir política de vigência, gera-se apenas a competência corrente; dias
  29–31, competências futuras ou retroativas, pagamento parcial, isenções,
  correção financeira e desligamento com histórico dependem de decisão de
  produto. A remoção de atleta com registros financeiros fica bloqueada.
- Avisos são internos, destinados à organização ou turma; não indicam envio
  externo. Aniversários usam a data civil em `America/Fortaleza`. Para 29 de
  fevereiro em ano não bissexto, não se escolhe outra data sem decisão de produto.
- Avaliações individuais são subjetivas e não constituem diagnóstico médico.
  Notas são guardadas em décimos; a média ignora atributos não avaliados e é
  arredondada para uma casa decimal pelo critério metade para cima. A faixa
  visual usa a média arredondada, inclusive quando ela resulta em 10,0.

As migrations e interfaces dessas regras exigem validação e aplicação no ambiente
alvo; sua presença no código não comprova Auth de produção nem homologação manual
em navegador.

## Fluxo de trabalho

1. Confirme branch, estado Git, objetivo, critérios e riscos. Preserve trabalho
   existente e carregue apenas as fontes e referências necessárias.
2. Inspecione o fluxo e suas dependências; planeje alterações pequenas.
3. Coordene um responsável por arquivo. Serialize lockfiles, contratos, banco,
   serviços e diretórios de build compartilhados.
4. Verifique do caso focado às fronteiras de maior risco, respeitando a
   política de testes e a autorização para cada ambiente.
5. Revise diff, consumidores e permissões atingidos. Relate arquivos,
   comportamento, evidências, falhas, testes não executados e pendências.
