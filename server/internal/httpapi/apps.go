package httpapi

import (
	"errors"
	"net/http"

	"rmm.local/server/internal/auth"
	"rmm.local/server/internal/share"
)

func (a API) appRoutes(m *http.ServeMux) {
	for _, action := range []string{"list", "start", "close"} {
		m.HandleFunc("POST /api/v1/agents/{id}/apps/"+action, a.user("admin", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
			var input struct {
				ID string `json:"id"`
			}
			if !decode(w, r, &input) {
				return
			}
			q := share.Request{Op: "app_" + action, Requester: c.Subject, Name: input.ID}
			if q.Validate() != nil {
				write(w, 400, map[string]string{"error": "Выберите программу из списка станции."})
				return
			}
			ctx, id := r.Context(), r.PathValue("id")
			agent, err := a.Agents.Get(ctx, id)
			if err != nil {
				fail(w, err)
				return
			}
			if agent.Status != "online" || agent.Version < 2 {
				write(w, 409, map[string]string{"error": "Станция недоступна или требует обновления агента."})
				return
			}
			target := id + "/" + q.Name
			audit := func(state string) error {
				_, err := a.Auth.DB.Exec(ctx, `INSERT INTO audit_log(actor,action,target) VALUES($1,$2,$3)`, c.Subject, "apps."+action+"."+state, target)
				return err
			}
			if action != "list" {
				if err := audit("requested"); err != nil {
					fail(w, err)
					return
				}
			}
			result, err := a.Share.Submit(ctx, id, q)
			switch {
			case errors.Is(err, share.ErrBusy):
				write(w, 409, map[string]string{"error": "Станция уже обрабатывает запрос. Повторите позже."})
				return
			case errors.Is(err, share.ErrExpired):
				write(w, 504, map[string]string{"error": "Станция не ответила. Обновите список перед повторным запросом."})
				return
			case err != nil:
				fail(w, err)
				return
			}
			if result.Error != "" {
				message := map[string]string{
					"disabled":        "Управление программами не настроено на станции.",
					"invalid":         "Обновите агент на станции.",
					"denied":          "Пользователь станции отклонил запрос.",
					"expired":         "Время запроса истекло.",
					"consent_timeout": "Время подтверждения на станции истекло.",
					"cooldown":        "Подождите 30 секунд перед повторным запросом.",
					"app_missing":     "Программы больше нет в разрешённом списке.",
					"app_running":     "Программа уже запущена через Station.",
					"app_stopped":     "Программа уже закрыта.",
				}[result.Error]
				if message == "" {
					message = "Станция не смогла выполнить действие."
				}
				write(w, 409, map[string]string{"error": message, "code": result.Error})
				return
			}
			if action != "list" {
				if err := audit("completed"); err != nil {
					fail(w, err)
					return
				}
			}
			write(w, 200, map[string]any{"apps": result.Apps})
		}))
	}
}
