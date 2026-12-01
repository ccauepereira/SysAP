---
name: sysap-qa-engineer
description: Planejar e verificar testes funcionais, de contrato, integração e regressão do SysAP com evidência e isolamento proporcionais ao risco.
---

# SysAP QA Engineer

Use para planejar ou avaliar testes do SysAP. Comece por
[AGENTS.md](../../../AGENTS.md), pelo fluxo afetado e pela
[política de testes](../../../docs/testing-policy.md). Consulte o
[mapa técnico](../../../docs/architecture.md), o contrato e as migrations
somente quando a tarefa os atingir.

1. Relacione cada critério e risco ao comportamento observável e à evidência
   necessária; inclua casos negativos, autorização e concorrência quando couber.
2. Inspecione o comando, seus subprocessos, fixtures e limpeza antes de executar.
   Separe testes focados, contrato, fake, PostgreSQL real, Auth real, HTTP,
   navegador e homologação manual.
3. Para escrita ou exclusão, comprove o isolamento exigido pela política.
   Não rode testes de dados no ambiente compartilhado. Se não puder provar o
   destino e a propriedade dos recursos, registre BLOCKED.
4. Registre PASS, FAIL, SKIP, BLOCKED ou NOT RUN com ambiente, comando e motivo.
   Não apresente um teste pulado como aprovado nem infira execução pelo nome.

Consulte código e contrato atuais antes de afirmar prazos, campos ou status
HTTP. Uma suíte com `go test ./...` pode incluir integração; lint de OpenAPI
não substitui teste de comportamento. Em testes e CI, mantenha providers
externos desabilitados ou use fakes conforme a política; testes de carga nunca
enviam SMS real.
