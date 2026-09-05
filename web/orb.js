(() => {
    "use strict";

    const canvas = document.getElementById("orb");
    const ctx = canvas.getContext("2d");
    const statusEl = document.getElementById("status");
    const transcriptEl = document.getElementById("transcript");

    // --- Config ---
    const SIZE = 400;
    const DPR = window.devicePixelRatio || 1;
    canvas.width = SIZE * DPR;
    canvas.height = SIZE * DPR;
    canvas.style.width = SIZE + "px";
    canvas.style.height = SIZE + "px";
    ctx.scale(DPR, DPR);

    const CX = SIZE / 2;
    const CY = SIZE / 2;
    const BASE_RADIUS = 80;

    // --- State ---
    let state = "idle";        // idle | listening | thinking | speaking | error
    let audioLevel = 0;        // 0-1 from mic or audio playback
    let phase = 0;
    let targetRadius = BASE_RADIUS;
    let currentRadius = BASE_RADIUS;
    let rings = [];            // expanding rings for idle/listening
    let particles = [];        // particles for thinking

    // --- Colors ---
    const COLORS = {
        idle:      { r: 80,  g: 80,  b: 80  },
        listening: { r: 59,  g: 130, b: 246 },
        thinking:  { r: 168, g: 85,  b: 247 },
        speaking:  { r: 34,  g: 197, b: 94  },
        error:     { r: 239, g: 68,  b: 68  },
    };

    function getColor(alpha = 1) {
        const c = COLORS[state] || COLORS.idle;
        return `rgba(${c.r},${c.g},${c.b},${alpha})`;
    }

    function getBrightColor(alpha = 1) {
        const c = COLORS[state] || COLORS.idle;
        const boost = 60;
        return `rgba(${Math.min(c.r + boost, 255)},${Math.min(c.g + boost, 255)},${Math.min(c.b + boost, 255)},${alpha})`;
    }

    // --- Audio Level (from AnalyserNode) ---
    let analyserNode = null;
    let dataArray = null;

    function setupAnalyser(source) {
        analyserNode = source.context.createAnalyser();
        analyserNode.fftSize = 256;
        analyserNode.smoothingTimeConstant = 0.8;
        source.connect(analyserNode);
        dataArray = new Uint8Array(analyserNode.frequencyBinCount);
    }

    function getMicLevel() {
        if (!analyserNode || !dataArray) return 0;
        analyserNode.getByteFrequencyData(dataArray);
        let sum = 0;
        for (let i = 0; i < dataArray.length; i++) sum += dataArray[i];
        return Math.min(sum / (dataArray.length * 128), 1);
    }

    // --- Canvas Drawing ---
    function drawIdle(t) {
        // Slow breathing
        const breathe = Math.sin(t * 0.001) * 5;
        const radius = BASE_RADIUS + breathe;

        // Outer glow
        const glow = ctx.createRadialGradient(CX, CY, radius * 0.3, CX, CY, radius * 2.2);
        glow.addColorStop(0, getColor(0.15));
        glow.addColorStop(1, getColor(0));
        ctx.fillStyle = glow;
        ctx.beginPath();
        ctx.arc(CX, CY, radius * 2.2, 0, Math.PI * 2);
        ctx.fill();

        // Core
        const core = ctx.createRadialGradient(CX - 15, CY - 15, 0, CX, CY, radius);
        core.addColorStop(0, getBrightColor(0.9));
        core.addColorStop(0.7, getColor(0.6));
        core.addColorStop(1, getColor(0.2));
        ctx.fillStyle = core;
        ctx.beginPath();
        ctx.arc(CX, CY, radius, 0, Math.PI * 2);
        ctx.fill();

        // Periodic ring
        if (Math.sin(t * 0.002) > 0.95 && rings.length < 2) {
            rings.push({ radius: radius, alpha: 0.4, born: t });
        }
    }

    function drawListening(t) {
        const level = getMicLevel();
        audioLevel = audioLevel * 0.7 + level * 0.3;

        const pulse = audioLevel * 25;
        targetRadius = BASE_RADIUS + pulse;

        // Glow scales with voice
        const glowSize = 1.8 + audioLevel * 0.8;
        const glow = ctx.createRadialGradient(CX, CY, targetRadius * 0.2, CX, CY, targetRadius * glowSize);
        glow.addColorStop(0, getColor(0.2 + audioLevel * 0.3));
        glow.addColorStop(1, getColor(0));
        ctx.fillStyle = glow;
        ctx.beginPath();
        ctx.arc(CX, CY, targetRadius * glowSize, 0, Math.PI * 2);
        ctx.fill();

        // Core
        const core = ctx.createRadialGradient(CX - 10, CY - 10, 0, CX, CY, targetRadius);
        core.addColorStop(0, getBrightColor(0.95));
        core.addColorStop(0.6, getColor(0.7));
        core.addColorStop(1, getColor(0.3));
        ctx.fillStyle = core;
        ctx.beginPath();
        ctx.arc(CX, CY, targetRadius, 0, Math.PI * 2);
        ctx.fill();

        // Burst rings on voice peaks
        if (audioLevel > 0.4 && rings.length < 3) {
            rings.push({ radius: targetRadius, alpha: 0.5, born: t });
        }
    }

    function drawThinking(t) {
        // Spinning glow with particles
        const spinAngle = t * 0.003;
        targetRadius = BASE_RADIUS + Math.sin(t * 0.004) * 4;

        // Spinning arc
        ctx.save();
        ctx.translate(CX, CY);
        ctx.rotate(spinAngle);
        ctx.strokeStyle = getColor(0.6);
        ctx.lineWidth = 2;
        ctx.beginPath();
        ctx.arc(0, 0, targetRadius + 15, 0, Math.PI * 1.2);
        ctx.stroke();
        ctx.restore();

        // Orbiting dots
        for (let i = 0; i < 3; i++) {
            const angle = spinAngle + (i * Math.PI * 2 / 3);
            const orbitR = targetRadius + 15;
            const x = CX + Math.cos(angle) * orbitR;
            const y = CY + Math.sin(angle) * orbitR;
            ctx.fillStyle = getColor(0.8);
            ctx.beginPath();
            ctx.arc(x, y, 3, 0, Math.PI * 2);
            ctx.fill();
        }

        // Core
        const core = ctx.createRadialGradient(CX, CY, 0, CX, CY, targetRadius);
        core.addColorStop(0, getBrightColor(0.8));
        core.addColorStop(0.7, getColor(0.5));
        core.addColorStop(1, getColor(0.15));
        ctx.fillStyle = core;
        ctx.beginPath();
        ctx.arc(CX, CY, targetRadius, 0, Math.PI * 2);
        ctx.fill();
    }

    function drawSpeaking(t) {
        const level = getMicLevel();
        audioLevel = audioLevel * 0.8 + level * 0.2;

        // Pulsing with output audio
        const pulse = Math.sin(t * 0.008) * 8 + audioLevel * 20;
        targetRadius = BASE_RADIUS + pulse;

        // Large outer aura
        const aura = ctx.createRadialGradient(CX, CY, targetRadius * 0.4, CX, CY, targetRadius * 2.5);
        aura.addColorStop(0, getColor(0.12 + audioLevel * 0.15));
        aura.addColorStop(1, getColor(0));
        ctx.fillStyle = aura;
        ctx.beginPath();
        ctx.arc(CX, CY, targetRadius * 2.5, 0, Math.PI * 2);
        ctx.fill();

        // Core
        const core = ctx.createRadialGradient(CX - 10, CY - 10, 0, CX, CY, targetRadius);
        core.addColorStop(0, getBrightColor(1));
        core.addColorStop(0.5, getColor(0.75));
        core.addColorStop(1, getColor(0.3));
        ctx.fillStyle = core;
        ctx.beginPath();
        ctx.arc(CX, CY, targetRadius, 0, Math.PI * 2);
        ctx.fill();

        // Rhythmic rings
        if (audioLevel > 0.2 && rings.length < 4) {
            rings.push({ radius: targetRadius, alpha: 0.4, born: t });
        }
    }

    function drawRings(t) {
        for (let i = rings.length - 1; i >= 0; i--) {
            const ring = rings[i];
            const age = (t - ring.born) / 1000;
            const expand = age * 40;
            const fade = Math.max(0, ring.alpha - age * 0.5);

            if (fade <= 0) {
                rings.splice(i, 1);
                continue;
            }

            ctx.strokeStyle = getColor(fade);
            ctx.lineWidth = 1.5;
            ctx.beginPath();
            ctx.arc(CX, CY, ring.radius + expand, 0, Math.PI * 2);
            ctx.stroke();
        }
    }

    // --- Render Loop ---
    function render(t) {
        ctx.clearRect(0, 0, SIZE, SIZE);

        // Smooth radius interpolation
        currentRadius += (targetRadius - currentRadius) * 0.15;

        switch (state) {
            case "idle":     drawIdle(t); break;
            case "listening": drawListening(t); break;
            case "thinking":  drawThinking(t); break;
            case "speaking":  drawSpeaking(t); break;
            case "error":    drawIdle(t); break; // fallback
        }

        drawRings(t);
        phase += 0.02;
        requestAnimationFrame(render);
    }

    requestAnimationFrame(render);

    // --- WebSocket ---
    let ws = null;
    let micStream = null;
    let audioContext = null;
    let scriptProcessor = null;
    let outputAudioContext = null;

    function connect() {
        const proto = location.protocol === "https:" ? "wss:" : "ws:";
        ws = new WebSocket(`${proto}//${location.host}/ws`);
        ws.binaryType = "arraybuffer";

        ws.onopen = () => {
            statusEl.textContent = "idle";
            statusEl.className = "label";
            startMic();
        };

        ws.onmessage = (e) => {
            if (e.data instanceof ArrayBuffer) {
                // Binary = audio
                playAudio(e.data);
                return;
            }
            // Text = JSON
            const msg = JSON.parse(e.data);
            handleMessage(msg);
        };

        ws.onclose = () => {
            statusEl.textContent = "disconnected";
            statusEl.className = "label error";
            setTimeout(connect, 2000);
        };

        ws.onerror = () => {
            ws.close();
        };
    }

    function handleMessage(msg) {
        switch (msg.type) {
            case "state":
                state = msg.state || "idle";
                statusEl.textContent = state;
                statusEl.className = "label " + state;
                // Reset playback schedule on new turn
                if (state === "thinking" || state === "speaking") {
                    nextPlayTime = 0;
                }
                break;
            case "transcript":
                transcriptEl.textContent = msg.text;
                transcriptEl.className = "transcript active";
                break;
            case "error":
                state = "error";
                statusEl.textContent = "error";
                statusEl.className = "label error";
                transcriptEl.textContent = msg.text;
                break;
        }
    }

    // --- Microphone ---
    async function startMic() {
        try {
            micStream = await navigator.mediaDevices.getUserMedia({
                audio: {
                    channelCount: 1,
                    sampleRate: 16000,
                    echoCancellation: true,
                    noiseSuppression: true,
                }
            });

            audioContext = new AudioContext({ sampleRate: 16000 });
            const source = audioContext.createMediaStreamSource(micStream);

            // Setup analyser for visual feedback
            setupAnalyser(source);

            // Downsample to 16kHz and send raw PCM
            scriptProcessor = audioContext.createScriptProcessor(4096, 1, 1);
            scriptProcessor.onaudioprocess = (e) => {
                // Mute mic while assistant is speaking/thinking or audio still playing
                if (state === "thinking" || state === "speaking") return;
                if (isPlayingBack()) return;
                if (ws && ws.readyState === WebSocket.OPEN) {
                    const float32 = e.inputBuffer.getChannelData(0);

                    // Downsample if needed
                    const targetRate = 16000;
                    const sourceRate = audioContext.sampleRate;
                    const ratio = sourceRate / targetRate;
                    const outputLen = Math.floor(float32.length / ratio);
                    const downsampled = new Float32Array(outputLen);

                    for (let i = 0; i < outputLen; i++) {
                        const pos = i * ratio;
                        const idx = Math.floor(pos);
                        const frac = pos - idx;
                        downsampled[i] = float32[idx] * (1 - frac) + (float32[idx + 1] || 0) * frac;
                    }

                    // Convert to int16
                    const pcm16 = new Int16Array(downsampled.length);
                    for (let i = 0; i < downsampled.length; i++) {
                        const s = Math.max(-1, Math.min(1, downsampled[i]));
                        pcm16[i] = s * 32767;
                    }

                    ws.send(pcm16.buffer);
                }
            };

            source.connect(scriptProcessor);
            scriptProcessor.connect(audioContext.destination);

            // Start VAD timer - send "process" after silence
            startVADDetector();

        } catch (err) {
            console.error("mic error:", err);
            statusEl.textContent = "mic blocked";
            statusEl.className = "label error";
        }
    }

    // --- Simple Energy-based VAD ---
    let speechStart = 0;
    let silenceStart = 0;
    let isSpeaking = false;
    const SILENCE_THRESHOLD = 0.06;   // raise to avoid ambient noise / speaker bleed
    const MIN_SPEECH_MS = 500;         // require 500ms of speech before accepting
    const SILENCE_TIMEOUT_MS = 2500;   // 2.5s silence to confirm end of full utterance

    function startVADDetector() {
        setInterval(() => {
            if (!analyserNode || !dataArray) return;
            // Don't process mic while we're speaking/thinking or audio still playing
            if (state === "thinking" || state === "speaking") {
                isSpeaking = false;
                return;
            }
            if (isPlayingBack()) {
                isSpeaking = false;
                return;
            }

            analyserNode.getByteFrequencyData(dataArray);

            // RMS energy (more robust than mean of frequency bins)
            let sumSq = 0;
            for (let i = 0; i < dataArray.length; i++) {
                const v = dataArray[i] / 255;
                sumSq += v * v;
            }
            const rms = Math.sqrt(sumSq / dataArray.length);

            const now = Date.now();

            if (rms > SILENCE_THRESHOLD) {
                if (!isSpeaking) {
                    isSpeaking = true;
                    speechStart = now;
                    silenceStart = now;
                }
                silenceStart = now; // reset silence timer while speech continues
            } else if (isSpeaking) {
                const speechDuration = silenceStart - speechStart;
                const silenceDuration = now - silenceStart;

                // Only fire after sustained speech followed by sustained silence
                if (speechDuration >= MIN_SPEECH_MS && silenceDuration >= SILENCE_TIMEOUT_MS) {
                    if (ws && ws.readyState === WebSocket.OPEN) {
                        ws.send(JSON.stringify({ type: "process" }));
                    }
                    isSpeaking = false;
                }
            }
        }, 100);
    }

    // --- Audio Playback ---
    let nextPlayTime = 0;
    let outputAnalyser = null;

    // True while scheduled TTS audio is still coming out of the speakers.
    // Backs up the server-driven state so the mic tail doesn't echo-trigger.
    function isPlayingBack() {
        return !!outputAudioContext && outputAudioContext.currentTime < nextPlayTime - 0.05;
    }

    function playAudio(pcmBuffer) {
        if (!outputAudioContext) {
            outputAudioContext = new AudioContext({ sampleRate: 24000 });
            outputAnalyser = outputAudioContext.createAnalyser();
            outputAnalyser.fftSize = 256;
            outputAnalyser.smoothingTimeConstant = 0.8;
            outputAnalyser.connect(outputAudioContext.destination);
            dataArray = new Uint8Array(outputAnalyser.frequencyBinCount);
        }

        const int16 = new Int16Array(pcmBuffer);
        const float32 = new Float32Array(int16.length);
        for (let i = 0; i < int16.length; i++) {
            float32[i] = int16[i] / 32768;
        }

        const buffer = outputAudioContext.createBuffer(1, float32.length, 24000);
        buffer.getChannelData(0).set(float32);

        const source = outputAudioContext.createBufferSource();
        source.buffer = buffer;
        source.connect(outputAnalyser);

        // Schedule chunk sequentially — no overlap
        const now = outputAudioContext.currentTime;
        if (nextPlayTime < now) {
            nextPlayTime = now;
        }
        source.start(nextPlayTime);
        nextPlayTime += buffer.duration;
    }

    // --- Init ---
    connect();
})();
