.PHONY: all build stt tts models clean help

all: models stt tts build

help:
	@echo "Keryx Voice Harness"
	@echo ""
	@echo "Targets:"
	@echo "  all    - Download models, build STT helper, install TTS deps, build Go binary"
	@echo "  models - Download Kokoro TTS model files"
	@echo "  stt    - Build Swift SpeechAnalyzer helper"
	@echo "  tts    - Install Python deps for Kokoro TTS (into .venv)"
	@echo "  build  - Build the Go binary"
	@echo "  clean  - Remove build artifacts"
	@echo ""
	@echo "Quick start:"
	@echo "  make all"
	@echo "  source .venv/bin/activate"
	@echo "  ./keryx"

models:
	@mkdir -p models
	@if [ ! -f "models/kokoro-v1.0.onnx" ]; then \
		echo "Downloading Kokoro ONNX model..."; \
		curl -L -o models/kokoro-v1.0.onnx "https://github.com/thewh1teagle/kokoro-onnx/releases/download/model-files-v1.1/kokoro-v1.0.onnx"; \
	fi
	@if [ ! -f "models/voices-v1.0.bin" ]; then \
		echo "Downloading Kokoro voices..."; \
		curl -L -o models/voices-v1.0.bin "https://github.com/thewh1teagle/kokoro-onnx/releases/download/model-files-v1.1/voices-v1.0.bin"; \
	fi

stt:
	@echo "Building SpeechAnalyzer Swift helper..."
	cd internal/stt/swift && swift build -c release

tts:
	@echo "Installing Python dependencies..."
	@if [ ! -d ".venv" ]; then python3 -m venv .venv; fi
	.venv/bin/pip install -r requirements.txt
	@echo "Patching kokoro-onnx int32 speed bug..."
	@.venv/bin/python -c "import pathlib, re; p=pathlib.Path('.venv/lib/python3.14/site-packages/kokoro_onnx/__init__.py'); t=p.read_text(); p.write_text(t.replace('np.array([speed], dtype=np.int32)', 'np.array([speed], dtype=np.float32)'))" 2>/dev/null || true

build: stt
	@echo "Building Go binary..."
	go build -o keryx ./cmd/keryx

clean:
	rm -rf keryx bin/ .venv models
	cd internal/stt/swift && swift package clean
