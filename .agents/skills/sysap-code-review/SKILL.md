---
name: sysap-code-review
description: Revisar código, contratos, persistência e segurança do SysAP com achados fundamentados e limites de evidência explícitos.
---

# SysAP Code Review

Use para revisão técnica ou diagnóstico de causa raiz. A revisão é somente de
leitura salvo pedido explícito de alteração. Consulte [AGENTS.md](../../../AGENTS.md),
o [mapa técnico](../../../docs/architecture.md) e a
[política de testes](../../../docs/testing-policy.md) conforme o risco.

1. Estabeleça objetivo, base, alterações e invariantes; preserve o trabalho
   existente. Siga consumidores e produtores, não apenas as linhas do diff.
2. Quando aplicável, confira OpenAPI, migrations, compatibilidade, autorização
   por papel e organização, sessão, MFA, RLS, privilégios e falhas parciais.
   Verifique validação de entrada, limites de requisição, CSRF, proteção de
   cookies, revogação de sessão e logs sem dados sensíveis quando atingidos.
   Diferencie entidades globais das vinculadas a organizações; não presuma uma
   política idêntica para todas as tabelas. Avalie rollback de migrations.
3. Examine se os testes cobrem comportamento real e casos negativos, sem
   confundir mocks, PostgreSQL, Auth, HTTP, navegador ou homologação. Execute
   somente verificações autorizadas e seguras conforme a política.
4. Relate cada achado com localização, evidência, impacto, confiança e menor
   direção de correção. Identifique hipóteses, limitações e testes não executados;
   não declare aprovação funcional apenas por leitura de código.

Não exponha credenciais, códigos, tokens ou dados pessoais em evidências.
