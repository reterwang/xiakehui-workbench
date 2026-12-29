package service

import "github.com/Tencent/WeKnora/internal/feishucli"

// BindFeishuCLI shares the exact same grant service with data sources and toolbox consent.
func (s *agentService) BindFeishuCLI(connection *feishucli.Service) { s.feishuCLI = connection }
