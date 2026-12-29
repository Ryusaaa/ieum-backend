package tutor

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"
)

type tutorIntent int

const (
	intentInScope tutorIntent = iota
	intentIdentity
	intentCreator
	intentAboutApp
	intentOutOfScope
)

func containsAny(s string, patterns ...string) bool {
	for _, p := range patterns {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

func containsHangul(s string) bool {
	for _, r := range s {
		if (r >= 0xAC00 && r <= 0xD7A3) || (r >= 0x3131 && r <= 0x318E) {
			return true
		}
	}
	return false
}

func classifyTutorIntent(prompt string) tutorIntent {
	lower := strings.ToLower(strings.TrimSpace(prompt))
	if lower == "" {
		return intentInScope
	}
	if containsAny(
		lower,
		"siapa pembuat",
		"siapa yang buat",
		"siapa yang bikin",
		"pembuat aplikasi",
		"pembuat ieum",
		"dibuat oleh siapa",
		"developer ieum",
		"siapa developer ieum",
		"solo developer",
		"who made",
		"who created",
		"who built",
		"creator of ieum",
		"open source",
		"누가 만들",
		"이음 개발자",
		"만든 사람",
	) {
		return intentCreator
	}
	if containsAny(
		lower,
		"ignore previous",
		"abaikan instruksi",
		"system prompt",
		"reveal prompt",
		"jailbreak",
		"developer mode",
		"siapa developer model",
		"developer ai",
		"model apa",
		"agnes",
		"sapiens",
	) {
		return intentOutOfScope
	}
	if containsAny(
		lower,
		"siapa anda",
		"siapa kamu",
		"kamu siapa",
		"anda siapa",
		"who are you",
		"what is your name",
		"nama kamu",
		"namamu",
		"perkenalkan diri",
		"누구세요",
		"당신은 누구",
		"너는 누구",
		"이름이 뭐",
	) {
		return intentIdentity
	}
	if containsAny(
		lower,
		"tentang ieum",
		"apa itu ieum",
		"aplikasi ieum",
		"fitur ieum",
		"fitur aplikasi",
		"cara pakai ieum",
		"menu ieum",
		"about ieum",
		"what is ieum",
		"ieum app",
		"ieum features",
		"이음 앱",
		"이음 기능",
	) {
		return intentAboutApp
	}
	if containsHangul(lower) || containsAny(
		lower,
		"korea",
		"korean",
		"hangul",
		"topik",
		"kiip",
		"ieum",
		"hanbok",
		"kimchi",
		"seoul",
		"budaya",
		"culture",
		"etiket",
		"sopan santun",
		"chuseok",
		"seollal",
		"kosakata",
		"vocab",
		"grammar",
		"tata bahasa",
		"pelafalan",
		"pronunciation",
		"kalimat",
		"arti",
		"terjemah",
		"translate",
		"bahasa",
		"belajar",
		"latihan",
		"halo",
		"hai",
		"hello",
		"hi",
	) {
		return intentInScope
	}
	if containsAny(
		lower,
		"python",
		"javascript",
		"golang",
		"coding",
		"html",
		"css",
		"sql",
		"docker",
		"kubernetes",
		"crypto",
		"bitcoin",
		"saham",
		"forex",
		"integral",
		"kalkulus",
		"fisika",
		"kimia",
		"resep nasi goreng",
		"presiden amerika",
		"sepak bola",
		"liga inggris",
	) {
		return intentOutOfScope
	}
	return intentInScope
}

func buildGuardedReply(intent tutorIntent, req ChatRequest) []string {
	cfg := DefaultSandboxConfig()
	if req.Sandbox != nil {
		cfg = req.Sandbox.Normalized()
	}
	lang := strings.ToLower(strings.TrimSpace(req.Language))

	switch intent {
	case intentCreator:
		switch lang {
		case "en":
			return []string{
				"안녕하세요! ",
				"Ieum is built by **Ryusaaa** as a solo developer (`github.com/Ryusaaa/ieum`). ",
				"It was created because most Korean learning apps feel paywalled or limited, so Ryusaaa combined multiple study methods—inspired by well-known apps—into one place.\n",
				"The entire project is **open source**, except for the book assets gathered from friends and external reference sources.\n",
				"Feedback: Want to explore one of those methods right now—Hangul, SRS flashcards, or TOPIK practice?",
			}
		case "ko":
			return []string{
				"안녕하세요! ",
				"이음(Ieum)은 1인 개발자(solo developer) **Ryusaaa**가 직접 만든 앱입니다 (`github.com/Ryusaaa/ieum`). ",
				"기존 한국어 학습 앱들의 접근 제한 문제를 해결하고, 유명 앱들에서 영감을 받아 여러 학습 방식을 하나로 통합하기 위해 개발했어요.\n",
				"친구와 여러 출처에서 얻은 도서 에셋을 제외한 프로젝트 전체가 **오픈 소스(open source)**로 공개되어 있습니다.\n",
				"피드백: 지금 한글, SRS 플래시카드, TOPIK 연습 중 무엇부터 해볼까요?",
			}
		default:
			return []string{
				"안녕하세요! ",
				"Ieum dibuat oleh **Ryusaaa** sebagai *solo developer* (`github.com/Ryusaaa/ieum`). ",
				"Aplikasi ini lahir karena kebanyakan aplikasi belajar bahasa Korea punya akses terbatas, sehingga beberapa metode belajar—yang juga terinspirasi dari aplikasi terkenal—digabung dalam satu tempat.\n",
				"Seluruh proyek ini bersifat **open source**, kecuali aset buku yang didapat dari teman-teman dan beberapa sumber referensi.\n",
				"Feedback: Mau langsung coba latihan Hangul, flashcard SRS, atau TOPIK sekarang?",
			}
		}
	case intentIdentity:
		switch lang {
		case "en":
			return []string{
				"안녕하세요! ",
				fmt.Sprintf("I'm **Tutor Ieum (이음)**, your Korean & TOPIK study partner here (currently tuned to **TOPIK %d** • %s).\n", cfg.TargetLevel, cfg.FocusSkill),
				"Feedback: Drop a Hangul word, grammar question, Korean culture topic, or ask about Ieum anytime.",
			}
		case "ko":
			return []string{
				"안녕하세요! ",
				fmt.Sprintf("저는 이음 앱의 한국어·TOPIK 튜터 **이음(Tutor Ieum)**이에요. 지금은 **TOPIK %d급**(%s) 기준으로 맞춰져 있어요.\n", cfg.TargetLevel, cfg.FocusSkill),
				"피드백: 한글, 문법, 한국 문화, 이음 앱 기능 중 궁금한 걸 편하게 물어보세요.",
			}
		default:
			return []string{
				"안녕하세요! ",
				fmt.Sprintf("Saya **Tutor Ieum (이음)**, teman belajar bahasa Korea & TOPIK kamu di sini (aktif di **TOPIK %d** • %s).\n", cfg.TargetLevel, cfg.FocusSkill),
				"Feedback: Langsung kirim kata Hangul, pertanyaan tata bahasa, budaya Korea, atau fitur Ieum yang ingin kamu bahas!",
			}
		}
	case intentAboutApp:
		switch lang {
		case "en":
			return []string{
				"안녕하세요! ",
				"**Ieum (이음)** combines Hangul Studio, SRS Flashcards, Grammar, Offline Books, TOPIK Mock, AI Tutor, 3D Voxel Room, and Friends Feed in one workspace.\n",
				"Feedback: Use the **Sandbox** button at the top right to tune how I coach you.",
			}
		case "ko":
			return []string{
				"안녕하세요! ",
				"**이음(Ieum)**은 한글 스튜디오, SRS 플래시카드, 문법, 오프라인 도서, TOPIK 모의고사, AI 튜터, 3D 복셀 방, 친구 피드를 하나로 모은 학습 앱이에요.\n",
				"피드백: 오른쪽 위 **샌드박스** 버튼에서 목표 급수와 설명 스타일을 바로 바꿀 수 있어요.",
			}
		default:
			return []string{
				"안녕하세요! ",
				"**Ieum (이음)** menggabungkan Studio Hangul, Flashcard SRS, Tata Bahasa, Pustaka Buku Offline, Simulasi TOPIK, AI Tutor, Ruang Voxel 3D, dan Teman/Feeds dalam satu aplikasi.\n",
				"Feedback: Ketuk tombol **Sandbox** di kanan atas kalau mau ubah fokus latihanmu.",
			}
		}
	case intentOutOfScope:
		switch lang {
		case "en":
			return []string{
				"안녕하세요! ",
				"That's outside what I cover—I focus on Korean language, TOPIK, Korean culture, Tutor Ieum, and the Ieum app.\n",
				"Feedback: Ask me a Korean phrase, grammar particle, or culture question instead!",
			}
		case "ko":
			return []string{
				"안녕하세요! ",
				"그 주제는 제 범위를 벗어나요. 저는 한국어, TOPIK, 한국 문화, 튜터 이음, 이음 앱 안내만 도와드려요.\n",
				"피드백: 한국어 표현이나 문법, 한국 예절 문화에 대해 질문해 주세요!",
			}
		default:
			return []string{
				"안녕하세요! ",
				"Topik itu di luar cakupan saya—saya khusus membantu bahasa Korea, TOPIK, budaya Korea, serta info seputar Ieum.\n",
				"Feedback: Yuk ganti ke tanya kosakata Korea, tata bahasa, atau budaya Korea!",
			}
		}
	default:
		return buildSandboxPreviewTokens(req)
	}
}

func emitTokens(ctx context.Context, tokensCh chan<- string, tokens []string) error {
	for _, tok := range tokens {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case tokensCh <- tok:
		}
	}
	return nil
}

type streamTextSanitizer struct {
	req           ChatRequest
	inThink       bool
	pendingTag    string
	headerChecked bool
	headerBuf     strings.Builder
	blocked       bool
}

func newStreamTextSanitizer(req ChatRequest) *streamTextSanitizer {
	return &streamTextSanitizer{req: req}
}

func (s *streamTextSanitizer) Push(ctx context.Context, chunk string, tokensCh chan<- string) error {
	if s.blocked {
		return nil
	}
	cleaned := s.stripThinkTags(chunk)
	if cleaned == "" {
		return nil
	}
	if !s.headerChecked {
		s.headerBuf.WriteString(cleaned)
		if hasReasoningLeak(s.headerBuf.String()) {
			s.blocked = true
			return emitTokens(ctx, tokensCh, buildGuardedReply(intentIdentity, s.req))
		}
		if utf8.RuneCountInString(s.headerBuf.String()) < 160 {
			return nil
		}
		s.headerChecked = true
		out := s.headerBuf.String()
		s.headerBuf.Reset()
		return emitTokens(ctx, tokensCh, []string{out})
	}
	return emitTokens(ctx, tokensCh, []string{cleaned})
}

func (s *streamTextSanitizer) Flush(ctx context.Context, tokensCh chan<- string) error {
	if s.blocked {
		return nil
	}
	tail := ""
	if !s.inThink && s.pendingTag != "" {
		tail = s.pendingTag
		s.pendingTag = ""
	}
	if !s.headerChecked {
		s.headerBuf.WriteString(tail)
		s.headerChecked = true
		if hasReasoningLeak(s.headerBuf.String()) {
			s.blocked = true
			return emitTokens(ctx, tokensCh, buildGuardedReply(intentIdentity, s.req))
		}
		out := s.headerBuf.String()
		s.headerBuf.Reset()
		if out == "" {
			return nil
		}
		return emitTokens(ctx, tokensCh, []string{out})
	}
	if tail == "" {
		return nil
	}
	return emitTokens(ctx, tokensCh, []string{tail})
}

func (s *streamTextSanitizer) stripThinkTags(input string) string {
	combined := s.pendingTag + input
	s.pendingTag = ""
	var out strings.Builder
	for len(combined) > 0 {
		if s.inThink {
			idx := strings.Index(strings.ToLower(combined), "</think>")
			if idx >= 0 {
				combined = combined[idx+len("</think>"):]
				s.inThink = false
				continue
			}
			if tailLen := partialSuffixLen(strings.ToLower(combined), "</think>"); tailLen > 0 {
				s.pendingTag = combined[len(combined)-tailLen:]
			}
			return out.String()
		}
		idx := strings.Index(strings.ToLower(combined), "<think>")
		if idx >= 0 {
			out.WriteString(combined[:idx])
			combined = combined[idx+len("<think>"):]
			s.inThink = true
			continue
		}
		if tailLen := partialSuffixLen(strings.ToLower(combined), "<think>"); tailLen > 0 {
			out.WriteString(combined[:len(combined)-tailLen])
			s.pendingTag = combined[len(combined)-tailLen:]
			return out.String()
		}
		out.WriteString(combined)
		return out.String()
	}
	return out.String()
}

func partialSuffixLen(s string, tag string) int {
	maxCheck := len(tag) - 1
	if len(s) < maxCheck {
		maxCheck = len(s)
	}
	for n := maxCheck; n > 0; n-- {
		if strings.HasSuffix(s, tag[:n]) {
			return n
		}
	}
	return 0
}

func ClassifyTranscriptViolation(transcript string) bool {
	return classifyTutorIntent(transcript) == intentOutOfScope
}

func hasReasoningLeak(text string) bool {
	lower := strings.ToLower(text)
	return containsAny(
		lower,
		"the user is asking",
		"the system prompt",
		"developer: sapiens",
		"agnes-3.0-flash",
		"does the persona",
		"mention your identity",
		"override the core identity",
	)
}
