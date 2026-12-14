package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"rmm.local/server/internal/auth"
	"rmm.local/server/internal/share"
)

func (a API) shareRoutes(m *http.ServeMux) {
	for _, op := range []string{"list", "upload", "download", "delete"} {
		m.HandleFunc("POST /api/v1/agents/{id}/share/"+op, a.user("admin", func(w http.ResponseWriter, r *http.Request, c *auth.Claims) {
			var input struct {
				Folder    string `json:"folder"`
				Drive     string `json:"drive"`
				Authorize bool   `json:"authorize"`
				Offset    int    `json:"offset"`
				Path      string `json:"path"`
				Name      string `json:"name"`
				Text      string `json:"text"`
				Content   []byte `json:"content"`
			}
			if op == "upload" {
				r.Body = http.MaxBytesReader(w, r.Body, share.MaxUploadEnvelope)
				d := json.NewDecoder(r.Body)
				if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF {
					write(w, 400, map[string]string{"error": "Некорректный запрос или превышен лимит загрузки"})
					return
				}
			} else if !decode(w, r, &input) {
				return
			}
			q := share.Request{
				Requester: c.Subject, Op: op, Folder: input.Folder,
				Drive: input.Drive, Authorize: input.Authorize, Offset: input.Offset,
				Path: input.Path, Name: input.Name, Text: input.Text, Content: input.Content,
			}
			if q.Drive != "" {
				q.Requester += "/" + c.ID
				q.Op = "disk_" + op
			}
			if q.Validate() != nil {
				message := "Проверьте имя файла, путь и размер. Лимит передачи одного файла — 2 МиБ."
				if op == "upload" && q.Drive == "" {
					message = "В папку обмена можно загружать TXT, CSV, PDF, PNG и JPEG до 2 МиБ."
				}
				write(w, 400, map[string]string{"error": message})
				return
			}
			ctx := r.Context()
			id := r.PathValue("id")
			agent, e := a.Agents.Get(ctx, id)
			if e != nil {
				fail(w, e)
				return
			}
			if agent.Version < 2 || agent.Status != "online" {
				write(w, 409, map[string]string{"error": "Станция недоступна или требует обновления агента"})
				return
			}
			// Record the authorized request before exposing it to the agent. Do not log contents.
			target := id + "/" + q.Folder + "/" + q.Path
			if q.Drive != "" {
				target = id + "/" + q.Drive + ":/" + q.Path
			}
			if q.Name != "" {
				target += "/" + q.Name
			}
			if _, e = a.Auth.DB.Exec(ctx, `INSERT INTO audit_log(actor,action,target) VALUES($1,$2,$3)`, c.Subject, "share."+op+".requested", target); e != nil {
				fail(w, e)
				return
			}
			v, e := a.Share.Submit(ctx, id, q)
			if errors.Is(e, share.ErrBusy) {
				write(w, 409, map[string]string{"error": "Станция уже обрабатывает запрос; повторите позже"})
				return
			}
			if errors.Is(e, share.ErrExpired) {
				write(w, 504, map[string]string{"error": "Станция не ответила за 45 секунд. Проверьте подключение и окно запроса на рабочей станции. Перед повторной загрузкой обновите список файлов."})
				return
			}
			if e != nil {
				fail(w, e)
				return
			}
			if v.Error != "" {
				msg := map[string]string{
					"disabled":           "Доступ к файлам выключен на станции.",
					"unavailable":        "Станция не может открыть выбранный объект. Проверьте путь и права доступа.",
					"exists":             "Файл с таким именем уже существует.",
					"expired":            "Время запроса истекло.",
					"invalid":            "Станция не поддерживает этот запрос. Обновите агент.",
					"denied":             "Пользователь станции отклонил запрос.",
					"consent_timeout":    "Время подтверждения на станции истекло.",
					"scope_expired":      "Доступ истёк. Запросите разрешение заново.",
					"folder_unavailable": "Выбранная папка или локальный диск недоступны на станции.",
					"cooldown":           "Подождите 30 секунд перед повторным запросом.",
					"dialog_unavailable": "На станции уже открыто окно подтверждения.",
					"too_large":          "Размер файла превышает 2 МиБ.",
				}[v.Error]
				write(w, 409, map[string]string{"error": msg, "code": v.Error})
				return
			}
			if _, e = a.Auth.DB.Exec(ctx, `INSERT INTO audit_log(actor,action,target) VALUES($1,$2,$3)`, c.Subject, "share."+op+".completed", target); e != nil {
				fail(w, e)
				return
			}
			if op == "download" {
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": q.Name}))
				w.Header().Set("X-Content-Type-Options", "nosniff")
				w.Header().Set("Cache-Control", "no-store")
				_, _ = w.Write(*v.Content)
				return
			}
			if v.Entries == nil {
				v.Entries = []share.Entry{}
			}
			// The server-generated request ID is not a browser capability.
			v.ID = ""
			write(w, 200, v)
		}))
	}
}
