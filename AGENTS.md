# Instruções para agentes de IA

Vale para qualquer assistente ou agente de IA (Claude, Kiro, Copilot, Cursor etc.) que trabalhe neste repositório.

## Documentação do projeto

Comece por [README.md](README.md) e pelas páginas em [docs/](docs/): configuração, saídas, remoto, rotação, redação, SMTP e decisões. Registre decisões novas em `docs/decisions/`.

## Regras gerais

- Código, comentários, documentação nova e logs em inglês.
- Siga os padrões já existentes no código antes de criar um novo.
- Erros: sentinela exportada (`var ErrX = errors.New(...)`) para condições que o chamador testa com `errors.Is`; tipo exportado para condições com dados (`errors.As`); o resto com `fmt.Errorf("contexto: %w", err)`. Mensagens em minúsculas, sem ponto final.
- Pacotes nomeados pelo que fornecem, nunca por tipo (`common`, `utils`, `models`, `helpers`).
- Todo `context` vai na primeira posição das chamadas que bloqueiam; encerramento limpo.
- Testes acompanham a mudança. Rode `go test ./...` e o `golangci-lint` antes de concluir.
- Logs sem dados pessoais nem segredos.
