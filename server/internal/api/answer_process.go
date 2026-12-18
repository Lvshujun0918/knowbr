package api

import (
	"knowbr/server/internal/models"
	"knowbr/server/internal/services"
)

const answerProcessKeep = 100

// appendAnswerProcess 把一次作答的过程元数据追加到会话留痕；未上报时直接跳过。
func (s *Server) appendAnswerProcess(sess *models.Session, kind, content string, in *models.AnswerProcessInput) {
	if sess == nil || in == nil {
		return
	}
	list, _ := decodeJSON[[]models.AnswerProcess](sess.AnswerProcessJSON)
	if list == nil {
		list = []models.AnswerProcess{}
	}
	list = append(list, services.BuildAnswerProcess(kind, content, *in))
	if len(list) > answerProcessKeep {
		list = list[len(list)-answerProcessKeep:]
	}
	sess.AnswerProcessJSON = encodeJSON(list)
}

// answerProcesses 读取会话的作答过程留痕，供教师端展示。
func answerProcesses(raw string) []models.AnswerProcess {
	list, _ := decodeJSON[[]models.AnswerProcess](raw)
	if list == nil {
		return []models.AnswerProcess{}
	}
	return list
}
