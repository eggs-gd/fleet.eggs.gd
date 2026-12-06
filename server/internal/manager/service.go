package manager

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/eggs-gd/fleet.eggs.gd/internal/health"
)

// Transcriber turns audio into text. Production wiring uses gpt-4o-transcribe.
type Transcriber interface {
	Transcribe(ctx context.Context, audio []byte, contentType string, vocabulary Vocabulary) (string, error)
}

// IntentClassifier turns free text into a structured Intent when fast-path misses.
type IntentClassifier interface {
	Classify(ctx context.Context, text string, vocabulary Vocabulary) (Intent, error)
}

// UnconfiguredTranscriber is the MVP stub until STT credentials are wired.
type UnconfiguredTranscriber struct{}

func (UnconfiguredTranscriber) Transcribe(context.Context, []byte, string, Vocabulary) (string, error) {
	return "", Failure{Code: FailureSTTNotConfigured, Message: "speech-to-text is not configured; submit text or wire gpt-4o-transcribe"}
}

// UnconfiguredClassifier is the MVP stub until a cheap structured-output model is wired.
type UnconfiguredClassifier struct{}

func (UnconfiguredClassifier) Classify(context.Context, string, Vocabulary) (Intent, error) {
	return Intent{}, Failure{Code: FailureLLMNotConfigured, Message: "manager LLM is not configured; use a deterministic command or wire structured-output model"}
}

// Service is Contour 1 (task management): Human → Manager → TaskService.
// It ends after TaskService accepts the command and returns an operator
// confirmation. It must not watch changes, launch agents, wait for
// executions, finalize, own change-detection walkers, or call providers
// directly (_docs/ARCHITECTURE.md).
type Service struct {
	Tasks       TaskManagement
	Board       BoardReader
	STT         Transcriber
	Classifier  IntentClassifier
	DataRoot    string
	RuntimeRoot string
	Health      *health.Monitor
	// OnProjectCardChanged, when set, is called after a tool writes a project
	// card so the live board picks the change up without a restart.
	OnProjectCardChanged func(project string)
}

func NewService(tasks TaskManagement, board BoardReader) *Service {
	return &Service{
		Tasks:      tasks,
		Board:      board,
		STT:        UnconfiguredTranscriber{},
		Classifier: UnconfiguredClassifier{},
	}
}

func (s *Service) projectCardChanged(project string) {
	if s.OnProjectCardChanged != nil {
		s.OnProjectCardChanged(project)
	}
}

func (s *Service) Vocabulary() Vocabulary {
	if s == nil || s.Board == nil {
		return BuildVocabulary(BoardView{})
	}
	return BuildVocabulary(s.Board.Board())
}

// SubmitText classifies and executes a text submission.
func (s *Service) SubmitText(ctx context.Context, req TextRequest) Response {
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return failResponse(Failure{Code: FailureValidation, Message: "text is required"})
	}
	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = "text"
	}

	intent, fail := ParseFastPath(text)
	if fail != nil {
		return failResponse(*fail)
	}
	if intent != nil {
		intent.RawTranscript = text
		return s.execute(ctx, *intent, PathDeterministic, source)
	}

	if s.Classifier == nil {
		s.Classifier = UnconfiguredClassifier{}
	}
	classified, err := s.Classifier.Classify(ctx, text, s.Vocabulary())
	if err != nil {
		return failureFromErr(err)
	}
	classified.RawTranscript = text
	if err := ValidateIntent(classified); err != nil {
		return failResponse(Failure{Code: FailureMalformedModelOutput, Message: err.Error()})
	}
	return s.execute(ctx, classified, PathLLM, source)
}

// SubmitAudio transcribes then runs the text pipeline.
func (s *Service) SubmitAudio(ctx context.Context, audio []byte, contentType string, source string) Response {
	if len(audio) == 0 {
		return failResponse(Failure{Code: FailureValidation, Message: "audio is required"})
	}
	if s.STT == nil {
		s.STT = UnconfiguredTranscriber{}
	}
	transcript, err := s.STT.Transcribe(ctx, audio, contentType, s.Vocabulary())
	if err != nil {
		return failureFromErr(err)
	}
	if source == "" {
		source = "voice"
	}
	resp := s.SubmitText(ctx, TextRequest{Text: transcript, Source: source})
	resp.Transcript = transcript
	return resp
}

// SubmitCommand executes an already-structured intent.
func (s *Service) SubmitCommand(ctx context.Context, req CommandRequest) Response {
	if err := ValidateIntent(req.Intent); err != nil {
		return failResponse(Failure{Code: FailureValidation, Message: err.Error()})
	}
	source := strings.TrimSpace(req.Source)
	if source == "" {
		source = "command"
	}
	return s.execute(ctx, req.Intent, PathCommand, source)
}

func (s *Service) execute(ctx context.Context, intent Intent, path, source string) Response {
	if s == nil || s.Tasks == nil {
		return failResponse(Failure{Code: FailureProviderError, Message: "task service is not configured"})
	}

	switch intent.Kind {
	case KindTask:
		return s.createTask(ctx, intent, path, source)
	case KindStatusChange:
		return s.patchStatus(ctx, intent, path)
	case KindComment:
		return s.addComment(ctx, intent, path)
	case KindAssigneeChange:
		return s.patchAssignee(ctx, intent, path)
	case KindPriorityChange:
		return s.patchPriority(ctx, intent, path)
	case KindCancel:
		return s.cancelTask(ctx, intent, path)
	case KindBoardCommand, KindQuestion:
		return s.lookup(ctx, intent, path)
	default:
		return failResponse(Failure{Code: FailureMalformedModelOutput, Message: fmt.Sprintf("unsupported kind %q", intent.Kind)})
	}
}

func failResponse(fail Failure) Response {
	return Response{OK: false, Failure: &fail}
}

func failureFromErr(err error) Response {
	var fail Failure
	if errors.As(err, &fail) {
		return failResponse(fail)
	}
	return failResponse(Failure{Code: FailureProviderError, Message: err.Error()})
}
