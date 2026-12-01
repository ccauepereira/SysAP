# Política prática de testes seguros

Esta política orienta testes locais e de CI; ela não cria isolamento técnico.
Leia os scripts e fixtures relevantes antes de executá-los. Restrições e
autorizações mais específicas do usuário prevalecem em cada tarefa.

## Seleção proporcional

1. Identifique critérios de aceitação, módulo, dependências e riscos; comece
   pela verificação estática ou teste focado que cobre a mudança.
2. Amplie para componentes, contrato e consumidores quando necessário. O lint
   do OpenAPI valida a especificação, mas não demonstra sozinho que API e
   clientes implementam o mesmo comportamento.
3. Para persistência, autorização, RLS, concorrência e migrations, use serviços
   reais comprovadamente isolados. Um teste com fake prova apenas a fronteira
   que ele exercita.
4. Para jornadas de usuário, diferencie chamadas HTTP, navegador real e
   homologação manual. Amplie a regressão antes da integração conforme o risco.

Inspecione os comandos e seus filhos: testes, typegen, compilação, caches e
formatadores podem escrever arquivos; ferramentas podem baixar dependências.
Não execute comandos que escrevam dados na instalação compartilhada. Não exponha
senhas, tokens, OTPs, dados pessoais, URLs de conexão ou conteúdo de `.env`.
Não leia, imprima, copie, versione ou modifique o `.env.local` existente da
instalação compartilhada. Um arquivo descartável em ambiente comprovadamente
isolado somente pode ser gerado e usado quando autorizado para a tarefa; não
copie arquivos de ambiente existentes nem exponha seus conteúdos.

O `.gitignore` é uma barreira parcial, não uma garantia contra segredos. Antes
de versionar, faça staging seletivo, revise o conteúdo incluído e execute o
scanner de segredos quando autorizado e seguro.

## Antes de qualquer teste que escreva ou apague dados

- Resolva o destino efetivo do processo e de cada subprocesso, sem revelar
  valores sensíveis. Verifique o banco e o Auth usados, não só os nomes de
  variáveis; confira também se há providers externos ou destinatários reais.
- Quando aplicável, identifique projeto Docker, containers, rede, volumes e
  portas, sua propriedade e vínculos. Confirme que são exclusivos e
  descartáveis e que nenhum volume ou serviço compartilhado será reutilizado.
- Confirme a identidade do banco e do Auth de destino por consultas seguras e
  metadados da instância, sem imprimir conexão ou credenciais. Compare o alvo
  dos testes com os recursos descartáveis preparados para a execução.
- Inspecione setup, testes e limpeza. Limpeza ampla ou reset exige instância
  descartável inteira; a limpeza e a parada devem atingir apenas recursos
  pertencentes à execução, também em caso de falha.
- Use dados sintéticos. Não reutilize usuários, organizações, sessões ou dados
  reais. Em testes automatizados, providers externos devem estar desabilitados
  ou substituídos por fakes autorizados.

Nome com `test`, endereço de loopback, stack parada ou UUIDs de fixture não são,
isoladamente, prova de isolamento. Se o destino ou a propriedade dos recursos
não puderem ser demonstrados, registre **BLOCKED** e não execute a operação.

## Comandos existentes que exigem atenção

| Comando | Efeito e condição |
| --- | --- |
| `pnpm check:api`, `pnpm test:api`, `pnpm check`, `pnpm test` | Executam `go test` com ambiente herdado. Com banco de teste configurado, podem gravar e limpar dados. Inspecione variáveis e testes; não presuma que a suíte seja somente unitária. |
| `pnpm check:web`, `pnpm test:web`, `pnpm openapi:lint` | Selecionar conforme o escopo. Next/typegen/build e testes podem gerar arquivos ou caches; confira quais arquivos de ambiente a ferramenta pode carregar. |
| `pnpm test:integration` | Inicia stack, faz reset/migrations, gera `.env.local`, roda testes, API e Web e tenta parar recursos. A verificação de stack parada não protege volumes persistentes. Execute apenas em ambiente descartável comprovado, como runner efêmero dedicado. |
| `pnpm db:reset` | Recria dados e aplica migrations/seeds no projeto local configurado. Nunca use no banco compartilhado. |
| `pnpm db:stop` | Para serviços do projeto configurado; o comando direto não verifica se pertencem à execução atual. |
| `pnpm db:env` | Gera e substitui `.env.local`. Não sobrescreva configuração existente; use somente arquivo descartável em ambiente isolado autorizado. |
| `pnpm security:dependencies`, `pnpm security:secrets` | A auditoria de dependências usa rede; o scanner usa Docker e cria temporários. Revise seus efeitos e permissões antes de executar. |
| `pnpm bootstrap:owner`, `pnpm email:smoke-test` | Provisionam identidade ou enviam e-mail real, respectivamente. Não são testes isolados por padrão. |
| `flutter analyze`, `flutter test`, formatadores | Podem resolver dependências e escrever caches; formatadores podem reescrever fontes. Testes mobile com fakes não comprovam integrações nativas ou backend real. |

O teste `TestManualActivationWithRealIsolatedAuth` exige configuração própria
e pode ser pulado; não o conte como cobertura quando a flag e seus pré-requisitos
não estiverem presentes. A suíte de autorização contém limpeza ampla em
`apps/api/internal/platform/authorization/authorization_integration_test.go`.
Essas limitações precisam de proteção técnica futura; esta política não alega
que o orquestrador atual já isole projetos, volumes e Auth automaticamente.

## Registro dos resultados

| Estado | Significado |
| --- | --- |
| **PASS** | Comportamento efetivamente executado e verificado no ambiente identificado. |
| **FAIL** | Evidência mostra divergência do critério esperado. |
| **SKIP** | Caso pulado; registrar motivo e cobertura que ficou faltando. |
| **BLOCKED** | Pré-requisito, serviço ou isolamento necessário não disponível ou não comprovado. |
| **NOT RUN** | Caso não executado; registrar o motivo. |

Relate comando, ambiente, resultado e limitações. Separe falha de código,
teste, ambiente ou causa ainda desconhecida; só chame uma falha de preexistente
com evidência de uma base comparável. Um comando verde com SKIP não comprova o
caso pulado. O Laya é advisory e não substitui testes ou revisão humana.
