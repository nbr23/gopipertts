'use strict';

const $ = id => document.getElementById(id);
const form = $('ttsForm');
const text = $('textInput');
const language = $('languageSelect');
const voice = $('voiceSelect');
const speaker = $('speakerSelect');
const speed = $('speedSelect');
const stream = $('streamToggle');
const generate = $('generate');
const audio = $('audioPlayer');
const download = $('download');
const seek = $('seek');
const track = document.querySelector('.track');
const volume = $('volume');
const dialog = document.querySelector('dialog');
const editor = document.querySelector('.editor');
let voices = [];
let request;
let noticeTimer;
let streamPreference = true;
let streamDuration = null;

function drawSignal() {
    const lines = $('signal').querySelector('g');
    for (let i = 0; i < 30; i++) {
        const t = i / 29;
        const line = document.createElementNS('http://www.w3.org/2000/svg', 'path');
        line.setAttribute('d', `M0 54 Q75 ${42 + t * 24} 130 54
            C210 ${74 - t * 40} ${210 + t * 50} ${28 + t * 26} ${265 + t * 60} ${36 + t * 30}
            S${354 + t * 65} ${136 - t * 105} ${420 + t * 70} ${42 + t * 4}
            S${505 + t * 80} ${67 + t * 60} ${575 + t * 50} ${64 - t * 26}
            S670 ${40 + t * 30} 760 54`);
        lines.append(line);
    }
}

function setTheme(dark) {
    document.documentElement.classList.toggle('dark', dark);
    $('theme').ariaLabel = dark ? 'Switch to light mode' : 'Switch to dark mode';
}

$('theme').onclick = () => {
    setTheme(!document.documentElement.classList.contains('dark'));
    try {
        localStorage.theme = document.documentElement.classList.contains('dark') ? 'dark' : 'light';
    } catch {}
};

function notice(message) {
    clearTimeout(noticeTimer);
    $('notice').textContent = message;
    noticeTimer = setTimeout(() => $('notice').textContent = '', 2500);
}

function showError(message, retry = false) {
    $('error').querySelector('span').textContent = message;
    $('retry').hidden = !retry;
    $('error').hidden = !message;
}

function updateSpeakers() {
    const selected = voices.find(item => item.key === voice.value);
    const speakers = Object.entries(selected.speaker_id_map || {}).sort((a, b) => a[1] - b[1]);
    speaker.replaceChildren(...speakers.map(([name]) => new Option(name, name)));
    $('speakerField').hidden = !speakers.length;
    $('copyVoice').title = 'Copy ' + voice.value;
    $('copySpeaker').title = 'Copy ' + speaker.value;
}

function updateVoices() {
    const options = voices.filter(item => item.language.code === language.value).map(item => {
        const name = item.name?.replaceAll('_', ' ');
        const label = name ? name[0].toUpperCase() + name.slice(1) : item.key;
        return new Option(item.quality ? label + ' · ' + item.quality : label, item.key);
    });
    voice.replaceChildren(...options);
    updateSpeakers();
}

function updateSpeed() {
    const rate = speed.valueAsNumber;
    $('rate').value = rate.toFixed(Number.isInteger(rate * 10) ? 1 : 2) + '×';
    speed.style.setProperty('--speed', (rate - speed.min) / (speed.max - speed.min) * 100 + '%');
}

function resetSettings() {
    language.value = voices.some(item => item.language.code === 'en_US')
        ? 'en_US' : language.options[0].value;
    updateVoices();
    speed.value = 1;
    updateSpeed();
    form.elements.format.value = 'wav';
    streamPreference = true;
    stream.checked = true;
    stream.disabled = false;
}

async function fetchVoices() {
    showError('');
    try {
        const response = await fetch('api/voices');
        if (!response.ok) throw new Error();
        voices = Object.values(await response.json());
        if (!voices.length) throw new Error();
        const languages = new Map();
        for (const {language: lang} of voices) {
            const name = lang.name_english || lang.code;
            languages.set(lang.code, lang.region && lang.name_english ? name + ' (' + lang.region + ')' : name);
        }
        const sorted = [...languages].sort((a, b) => a[1].localeCompare(b[1]));
        language.replaceChildren(...sorted.map(([code, label]) => new Option(label, code)));
        resetSettings();
        for (const control of [language, voice, $('copyVoice'), $('reset'), generate]) {
            control.disabled = false;
        }
    } catch {
        language.replaceChildren(new Option('Unavailable'));
        showError('Could not load voices.', true);
    }
}

async function copyId(select) {
    try {
        await navigator.clipboard.writeText(select.value);
        notice('Copied ' + select.value);
    } catch {
        window.prompt('Copy ID', select.value);
    }
}

$('copyVoice').onclick = () => copyId(voice);
$('copySpeaker').onclick = () => copyId(speaker);
$('retry').onclick = fetchVoices;
$('reset').onclick = () => {
    resetSettings();
    clearAudio();
    notice('Voice settings reset');
};
language.onchange = updateVoices;
voice.onchange = updateSpeakers;
speaker.onchange = () => $('copySpeaker').title = 'Copy ' + speaker.value;
speed.oninput = updateSpeed;

stream.onchange = () => streamPreference = stream.checked;
form.onchange = event => {
    if (event.target.name !== 'format') return;
    stream.disabled = form.elements.format.value === 'mp3';
    stream.checked = !stream.disabled && streamPreference;
};

$('streamInfo').onbeforetoggle = event => {
    if (event.newState === 'open') {
        const rect = $('help').getBoundingClientRect();
        $('streamInfo').style.left = Math.max(12, rect.left - 112) + 'px';
        $('streamInfo').style.bottom = window.innerHeight - rect.top + 6 + 'px';
    }
};

const samples = [
    'The morning train wound its way through the hills. Beyond the last tunnel, the sea stretched out beneath a cloudless sky.',
    'How would it sound if you could hear the colors of a sunset?',
    'The little fox listened carefully. Somewhere in the tall grass, a tiny bell began to ring.'
];
let sample = 0;

function updateText() {
    text.setCustomValidity('');
    const length = text.value.length;
    $('count').textContent = length.toLocaleString() + (length === 1 ? ' character' : ' characters');
    $('clear').disabled = !length;
    $('sample').hidden = length > 0 && !samples.includes(text.value);
}

function setText(value) {
    text.value = value;
    text.dispatchEvent(new Event('input', {bubbles: true}));
    text.focus();
}

text.oninput = updateText;
$('sample').onclick = () => setText(samples[sample++ % samples.length]);
$('clear').onclick = () => setText('');

function toggleEditor() {
    const expanded = editor.classList.toggle('expanded');
    $('expand').title = $('expand').ariaLabel = expanded ? 'Collapse editor' : 'Expand editor';
    for (const section of document.querySelectorAll('header, .settings, .actions, .player')) {
        section.inert = expanded;
    }
    text.focus();
}

$('expand').onclick = toggleEditor;
$('shortcuts').onclick = () => dialog.showModal();
document.addEventListener('keydown', event => {
    if (dialog.open || event.isComposing) return;
    if (event.key === 'Escape' && editor.classList.contains('expanded')) toggleEditor();
    if ((event.ctrlKey || event.metaKey) && event.key === 'Enter' && !generate.disabled) {
        event.preventDefault();
        form.requestSubmit();
    }
    if (event.code === 'Space' && event.target === document.body && !$('play').disabled) {
        event.preventDefault();
        togglePlayback();
    }
});

function time(seconds) {
    return Math.floor(seconds / 60) + ':' + String(Math.floor(seconds % 60)).padStart(2, '0');
}

function drawTrack() {
    let bars = '';
    const {clientWidth, clientHeight} = track;
    for (let x = 2; x < clientWidth; x += 5) {
        const peak = Math.abs(Math.sin(x * .038) * Math.cos(x * .013));
        const h = 2 + Math.round((8 + 25 * peak) * Math.abs(Math.sin(19 * x)));
        bars += `M${x} ${(clientHeight - h) / 2}v${h}`;
    }
    track.querySelector('path').setAttribute('d', bars);
}

async function loadStreamDuration(signal) {
    try {
        const response = await fetch(audio.src + '/duration', {signal});
        if (response.status !== 200) return;
        const {duration} = await response.json();
        if (signal.aborted || !Number.isFinite(duration) || duration <= 0) return;
        streamDuration = duration;
        updateProgress();
    } catch {}
}

function updateProgress() {
    const duration = streamDuration ?? (Number.isFinite(audio.duration) ? audio.duration : 0);
    if (streamDuration === 0 && audio.currentTime === audio.duration) return;
    const current = duration ? Math.min(audio.currentTime, duration) : audio.currentTime;
    $('current').textContent = time(current);
    $('duration').textContent = !duration && audio.hasAttribute('src') ? '–:––' : time(duration);
    seek.max = duration || 1;
    seek.value = duration ? current : 0;
    seek.disabled = streamDuration !== null || !duration || !audio.seekable.length || !audio.seekable.end(0);
    seek.title = duration && seek.disabled ? 'Turn off streaming to seek' : '';
    seek.ariaValueText = duration ? time(current) + ' of ' + time(duration) : time(current);
    $('played').setAttribute('offset', duration ? current / duration : 0);
}

function updatePlay() {
    $('play').classList.toggle('playing', !audio.paused);
    $('play').ariaLabel = audio.paused ? 'Play' : 'Pause';
}

async function togglePlayback() {
    if (!audio.paused) {
        audio.pause();
        return;
    }
    try {
        await audio.play();
    } catch (error) {
        if (error.name === 'NotAllowedError') {
            setBusy(false);
            $('play').disabled = false;
            notice('Press play to listen');
        }
    }
}

$('play').onclick = togglePlayback;
$('mute').onclick = () => {
    audio.muted = !audio.muted && audio.volume > 0;
    if (!audio.volume) audio.volume = 1;
};
volume.oninput = () => {
    audio.volume = volume.valueAsNumber;
    audio.muted = false;
};
audio.onvolumechange = () => {
    const silent = audio.muted || !audio.volume;
    $('mute').classList.toggle('muted', silent);
    $('mute').ariaLabel = silent ? 'Unmute' : 'Mute';
    volume.value = silent ? 0 : audio.volume;
    volume.style.setProperty('--level', volume.valueAsNumber * 100 + '%');
};
seek.oninput = () => audio.currentTime = seek.valueAsNumber;
audio.onplay = audio.onpause = updatePlay;
audio.ontimeupdate = audio.ondurationchange = audio.onprogress = updateProgress;
new ResizeObserver(drawTrack).observe(track);

function setBusy(busy) {
    generate.disabled = busy || !voice.value;
    generate.setAttribute('aria-busy', busy);
    generate.querySelector('span').textContent = busy ? 'Generating…' : 'Generate speech';
}

function clearAudio() {
    request?.abort();
    request = null;
    streamDuration = null;
    if (audio.hasAttribute('src')) {
        URL.revokeObjectURL(audio.src);
        audio.removeAttribute('src');
        audio.load();
        updatePlay();
        updateProgress();
    }
    $('play').disabled = true;
    download.removeAttribute('href');
    download.ariaDisabled = 'true';
    setBusy(false);
    if (voice.value && !$('error').hidden) showError('');
}

form.oninput = clearAudio;
audio.onerror = () => {
    clearAudio();
    showError('Could not play the audio. Try another voice or turn off streaming.');
};
audio.oncanplay = () => {
    setBusy(false);
    $('play').disabled = false;
    download.href = audio.src;
    download.ariaDisabled = 'false';
};

form.onsubmit = async event => {
    event.preventDefault();
    if (!text.value.trim()) {
        text.setCustomValidity('Enter some text to generate speech.');
        text.reportValidity();
        return;
    }
    if (editor.classList.contains('expanded')) toggleEditor();
    clearAudio();
    setBusy(true);
    request = new AbortController();
    const {signal} = request;
    const streaming = stream.checked;
    const outputFormat = form.elements.format.value;
    const slug = text.value.trim().split(/\s+/, 4).join('-').toLowerCase()
        .replace(/[^\p{L}\p{N}-]/gu, '').slice(0, 64);
    try {
        const response = await fetch(streaming ? 'api/tts/stream' : 'api/tts', {
            method: 'POST',
            headers: {'Content-Type': 'application/json'},
            body: JSON.stringify({
                text: text.value,
                voice: voice.value,
                speaker: speaker.value || null,
                speed: speed.valueAsNumber,
                outputFormat
            }),
            signal
        });
        if (!response.ok) throw new Error();
        const data = streaming ? await response.json() : await response.blob();
        if (signal.aborted) return;
        download.download = (slug || 'speech') + '.' + outputFormat;
        if (streaming) {
            streamDuration = 0;
            audio.addEventListener('loadedmetadata', () => loadStreamDuration(signal), {once: true, signal});
        }
        audio.src = streaming ? 'api/tts/stream/' + data.streamId : URL.createObjectURL(data);
        togglePlayback();
    } catch {
        if (signal.aborted) return;
        setBusy(false);
        showError('Could not generate speech. Check your connection or try another voice.');
    }
};

drawSignal();
try {
    setTheme(localStorage.theme === 'dark');
} catch {}
updateSpeed();
updateText();
fetchVoices();
