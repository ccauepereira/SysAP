---
name: sysap-frontend-qa
description: Avaliar UX, acessibilidade, identidade visual e responsividade das interfaces SysAP com evidência proporcional à mudança.
---

# SysAP Frontend QA

Use para revisão visual, acessibilidade e comportamento de interface. Consulte
[AGENTS.md](../../../AGENTS.md), [identidade da marca](../../../assets/brand/README.md)
e, quando for executar verificações, a
[política de testes](../../../docs/testing-policy.md). O
[mapa técnico](../../../docs/architecture.md) identifica rotas e componentes.

- Avalie hierarquia, estados, navegação, conteúdo cortado e rolagem acidental
  nos tamanhos relevantes, incluindo celular e desktop quando aplicável. Em
  revisão responsiva ampla, considere 360, 390, 768 e 1440 pixels de largura.
- Confira contraste, foco visível, teclado, semântica, nomes acessíveis,
  mensagens de erro e áreas de toque conforme WCAG 2.2 AA; considere alvos de
  44 × 44 pixels em telas de toque. Use os tokens e a logo canônicos sem
  distorção; não dependa apenas de cor para transmitir estado.
- Verifique carregamento, vazio, erro e sucesso contra o contrato disponível;
  não apresente dados fictícios ou ações simuladas como resultados reais.
- Quando houver navegador seguro, registre rotas, tamanhos e evidências reais.
  Sem preview, informe que a análise é estática e não declare revisão visual
  aprovada. Uma auditoria é somente leitura, salvo pedido de correção; não
  altere backend ou regras de negócio para adequar uma interface.

Relate achados com componente, condição, impacto e evidência; preserve o
trabalho existente e aplique a política de isolamento a qualquer fluxo testado.
