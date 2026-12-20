package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/go-chi/chi/v5"
	"opsseek/backend/authorization"
	"opsseek/backend/skill"
)

func readSkillUpload(w http.ResponseWriter, r *http.Request) (skill.ImportInput, bool) {
	input := skill.ImportInput{ScopeID: r.URL.Query().Get("scope_id")}
	reader, err := r.MultipartReader()
	if err != nil {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "请使用 multipart 上传技能文件")
		return input, false
	}
	seen := map[string]bool{}
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return input, skillUploadError(w, r, err)
		}
		name := part.FormName()
		if seen[name] || name != "file" && name != "selections" {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "重复或不支持的上传字段")
			return input, false
		}
		seen[name] = true
		limit := int64(64 << 10)
		if name == "file" {
			limit = skill.MaxImportBytes
			input.Filename = part.FileName()
		}
		data, err := io.ReadAll(io.LimitReader(part, limit+1))
		if err != nil {
			return input, skillUploadError(w, r, err)
		}
		if int64(len(data)) > limit {
			writeError(w, r, http.StatusRequestEntityTooLarge, "payload_too_large", "技能上传内容超出大小限制")
			return input, false
		}
		if name == "file" {
			input.Content = data
		} else if err = json.Unmarshal(data, &input.Selections); err != nil {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "技能选择格式错误")
			return input, false
		}
	}
	if len(input.Content) == 0 {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "请上传 SKILL.md 或技能压缩包")
		return input, false
	}
	return input, true
}

func skillUploadError(w http.ResponseWriter, r *http.Request, err error) bool {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, r, http.StatusRequestEntityTooLarge, "payload_too_large", "技能上传内容超出大小限制")
	} else {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "技能上传内容不完整")
	}
	return false
}

func (h aiHandler) authorizeSkillUpload(w http.ResponseWriter, r *http.Request) bool {
	filter, ok := authorization.ScopeFilterFromContext(r.Context())
	if !ok || !filter.Allows(r.URL.Query().Get("scope_id")) {
		writeAIError(w, r, authorization.ErrForbidden)
		return false
	}
	return true
}

func (h aiHandler) previewSkillImport(w http.ResponseWriter, r *http.Request) {
	if !h.authorizeSkillUpload(w, r) {
		return
	}
	input, ok := readSkillUpload(w, r)
	if !ok {
		return
	}
	items, err := h.skills.Preview(r.Context(), input)
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, collection(items))
}

type extractedSkillPackage struct {
	Root  string            `json:"root"`
	Files []skill.FileInput `json:"files"`
}

func (h aiHandler) extractSkillImport(w http.ResponseWriter, r *http.Request) {
	if !h.authorizeSkillUpload(w, r) {
		return
	}
	input, ok := readSkillUpload(w, r)
	if !ok {
		return
	}
	packages, err := h.skills.Preview(r.Context(), input)
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	if len(packages) != 1 || packages[0].HasErrors() {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "请导入一个格式有效的单技能包")
		return
	}
	item := extractedSkillPackage{Root: packages[0].Root, Files: make([]skill.FileInput, 0, len(packages[0].Files))}
	for _, file := range packages[0].Files {
		item.Files = append(item.Files, skill.FileInput{Path: file.Path, Content: file.Content})
	}
	writeJSON(w, http.StatusOK, map[string]any{"item": item})
}
func (h aiHandler) importSkills(w http.ResponseWriter, r *http.Request) {
	if !h.authorizeSkillUpload(w, r) {
		return
	}
	input, ok := readSkillUpload(w, r)
	if !ok {
		return
	}
	items, err := h.skills.Import(r.Context(), currentUser(r).ID, input)
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	h.record(r, "skill.import", "scope", input.ScopeID, input.ScopeID)
	writeJSON(w, http.StatusCreated, collection(items))
}
func (h aiHandler) getSkillVersion(w http.ResponseWriter, r *http.Request) {
	v, err := h.skills.GetVersion(r.Context(), chi.URLParam(r, "versionID"))
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}
func (h aiHandler) readSkillFile(w http.ResponseWriter, r *http.Request) {
	f, err := h.skills.ReadFile(r.Context(), chi.URLParam(r, "versionID"), r.URL.Query().Get("path"))
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	// Download untrusted files as data; never render package HTML on this origin.
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(f.Path)}))
	_, _ = w.Write(f.Content)
}
func (h aiHandler) exportSkill(w http.ResponseWriter, r *http.Request) {
	name, data, err := h.skills.Export(r.Context(), chi.URLParam(r, "versionID"))
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	_, _ = w.Write(data)
}
func (h aiHandler) copySkill(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ScopeID string `json:"scope_id"`
		Name    string `json:"name"`
	}
	if !decodeRequest(w, r, &body) {
		return
	}
	body.ScopeID = strings.TrimSpace(body.ScopeID)
	if h.authorization == nil {
		writeAIError(w, r, authorization.ErrForbidden)
		return
	}
	manage, err := h.authorization.ScopeFilter(r.Context(), authorization.Subject{UserID: currentUser(r).ID}, authorization.SkillManage)
	if err != nil || !manage.Allows(body.ScopeID) {
		writeAIError(w, r, authorization.ErrForbidden)
		return
	}
	// Copy also needs read access to the source; keep the read filter in context.
	v, err := h.skills.Copy(r.Context(), currentUser(r).ID, chi.URLParam(r, "versionID"), body.ScopeID, body.Name)
	if err != nil {
		writeAIError(w, r, err)
		return
	}
	h.record(r, "skill.copy", "skill", v.SkillID, body.ScopeID)
	writeJSON(w, http.StatusCreated, v)
}
func (h aiHandler) deleteSkill(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "skillID")
	if err := h.skills.Delete(r.Context(), id); err != nil {
		writeAIError(w, r, err)
		return
	}
	h.record(r, "skill.delete", "skill", id, "")
	w.WriteHeader(http.StatusNoContent)
}
