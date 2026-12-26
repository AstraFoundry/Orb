//! WebSocket adapters ported from infrastructure/realtime/{openai,dashscope,
//! gemini,internal/compatible}. A session owns its socket and upstream IDs.
//! Delay tool dispatch until the correlated final user transcript exists.
//! Tool calls and device drains cannot block ingestion of a new interruption.
use super::{
    Profile, Runtime, Turn, Voice,
    audio::{decode_pcm, pcm16, resample},
    cascade,
    llm::{fallback, validate_url, value},
};
use anyhow::{Result, anyhow, bail, ensure};
use base64::{Engine, engine::general_purpose::STANDARD};
use futures_util::{SinkExt, StreamExt};
use serde_json::{Value, json};
use std::{
    collections::{BTreeMap, VecDeque},
    time::Duration,
};
use tokio::{sync::mpsc, time::timeout};
use tokio_tungstenite::{
    MaybeTlsStream, WebSocketStream, connect_async,
    tungstenite::{Message, client::IntoClientRequest},
};
type Socket = WebSocketStream<MaybeTlsStream<tokio::net::TcpStream>>;

pub(super) enum Command {
    Cancel,
    Text(Turn, String),
}
#[derive(Clone, Copy, PartialEq)]
enum Provider {
    OpenAi,
    Dash,
    Gemini,
}
impl Provider {
    fn of(p: &Profile) -> Result<Self> {
        Ok(match p.provider.as_str() {
            "openai" => Self::OpenAi,
            "dashscope" => Self::Dash,
            "gemini" | "google" => Self::Gemini,
            _ => bail!("Unknown realtime source"),
        })
    }
    fn endpoint(self, p: &Profile) -> Result<reqwest::Url> {
        let (host, path) = match self {
            Self::OpenAi => ("wss://api.openai.com", "/v1/realtime"),
            Self::Dash => ("wss://dashscope.aliyuncs.com", "/api-ws/v1/realtime"),
            Self::Gemini => (
                "wss://generativelanguage.googleapis.com",
                "/ws/google.ai.generativelanguage.v1beta.GenerativeService.BidiGenerateContent",
            ),
        };
        let mut url = reqwest::Url::parse(fallback(&p.base_url, host))
            .map_err(|_| anyhow!("Invalid realtime endpoint"))?;
        match url.scheme() {
            "https" => {
                let _ = url.set_scheme("wss");
            }
            "http" => {
                let _ = url.set_scheme("ws");
            }
            _ => (),
        }
        validate_url(&url, true)?;
        if matches!(url.path(), "/" | "/v1" | "/v1beta" | "/compatible-mode/v1") {
            url.set_path(path);
        }
        if self == Self::Gemini {
            url.query_pairs_mut().append_pair("key", &p.key);
        } else {
            url.query_pairs_mut().append_pair("model", &p.model);
        }
        Ok(url)
    }
    fn setup(self, p: &Profile, voice: &str, instructions: &str, tools: Vec<Value>) -> Value {
        let functions: Vec<_> = tools.iter().map(|t| &t["function"]).collect();
        match self {
            Self::Gemini => {
                let functions:Vec<_>=functions.iter().map(|f|json!({"name":f["name"],"description":f["description"],"parametersJsonSchema":f["parameters"]})).collect();
                let mut generation = json!({"responseModalities":["AUDIO"]});
                if !voice.is_empty() {
                    generation["speechConfig"] =
                        json!({"voiceConfig":{"prebuiltVoiceConfig":{"voiceName":voice}}});
                }
                json!({"setup":{"model":format!("models/{}",p.model.trim_start_matches("models/")),
                    "generationConfig":generation,"systemInstruction":{"parts":[{"text":instructions}]},
                    "inputAudioTranscription":{},"outputAudioTranscription":{},"tools":[{"functionDeclarations":functions}]}})
            }
            Self::OpenAi => {
                let functions:Vec<_>=functions.iter().map(|f|json!({"type":"function","name":f["name"],"description":f["description"],"parameters":f["parameters"]})).collect();
                let format = json!({"type":"audio/pcm","rate":24000});
                let mut output = json!({"format":format});
                if !voice.is_empty() {
                    output["voice"] = json!(voice);
                }
                json!({"type":"session.update","session":{"type":"realtime","instructions":instructions,"tools":functions,"output_modalities":["audio"],
                    "audio":{"input":{"format":format,"transcription":{"model":"gpt-4o-mini-transcribe"},
                        "turn_detection":{"type":"server_vad","create_response":true,"interrupt_response":true}},
                        "output":output}}})
            }
            Self::Dash => {
                let kind = if p.model.starts_with("qwen-audio-3.1-") {
                    "smart_turn_v2"
                } else if p.model.starts_with("qwen-audio-") {
                    "smart_turn"
                } else {
                    "semantic_vad"
                };
                let mut s = json!({"modalities":["text","audio"],"instructions":instructions,"tools":tools,"turn_detection":{"type":kind}});
                if p.model.starts_with("qwen3.8-omni") {
                    s["audio"] = json!({"input":{"format":{"type":"pcm","sample_rate":16000}},"output":{"format":{"type":"pcm","sample_rate":24000},"voice":fallback(voice,"Tina")}});
                } else {
                    s["input_audio_format"] = json!("pcm");
                    s["output_audio_format"] = json!("pcm");
                    let voice = if p.model.starts_with("qwen3.5-omni") {
                        fallback(voice, "Ethan")
                    } else if kind == "smart_turn_v2" {
                        fallback(voice, "longanqian_v3.1")
                    } else {
                        voice
                    };
                    if !voice.is_empty() {
                        s["voice"] = json!(voice);
                    }
                }
                json!({"type":"session.update","session":s})
            }
        }
    }
    fn input(self, pcm: &[f32]) -> Result<Value> {
        if self == Self::Gemini {
            Ok(
                json!({"realtimeInput":{"audio":{"data":STANDARD.encode(pcm16(pcm)?),"mimeType":"audio/pcm;rate=16000"}}}),
            )
        } else {
            let pcm = if self == Self::OpenAi {
                pcm16(&resample(pcm, 16000, 24000))?
            } else {
                pcm16(pcm)?
            };
            Ok(json!({"type":"input_audio_buffer.append","audio":STANDARD.encode(pcm)}))
        }
    }
    fn text(self, text: &str) -> Vec<Value> {
        if self == Self::Gemini {
            vec![
                json!({"clientContent":{"turnComplete":true,"turns":[{"role":"user","parts":[{"text":text}]}]}}),
            ]
        } else {
            vec![
                json!({"type":"conversation.item.create","item":{"type":"message","role":"user","content":[{"type":"input_text","text":text}]}}),
                json!({"type":"response.create"}),
            ]
        }
    }
}
async fn write(ws: &mut Socket, msg: Value) -> Result<()> {
    timeout(
        Duration::from_secs(8),
        ws.send(Message::Text(msg.to_string().into())),
    )
    .await?
    .map_err(|_| anyhow!("Realtime connection interrupted"))
}
async fn read(ws: &mut Socket) -> Result<Value> {
    loop {
        let msg = ws
            .next()
            .await
            .ok_or_else(|| anyhow!("Realtime connection closed"))?
            .map_err(|_| anyhow!("Realtime stream interrupted"))?;
        match msg {
            Message::Text(_) | Message::Binary(_) => {
                ensure!(msg.len() <= 16 * 1024 * 1024, "Realtime event too large");
                let event: Value = super::proposal::decode(&msg.into_data())?;
                if event["type"] == "error" || event["error"].is_object() {
                    if event["error"]["code"] == "response_cancel_not_active" {
                        continue;
                    }
                    bail!("Realtime provider rejected a request")
                }
                return Ok(event);
            }
            Message::Close(_) => bail!("Realtime stream closed"),
            _ => continue,
        }
    }
}
async fn open(provider: Provider, p: &Profile, rt: &Runtime) -> Result<Socket> {
    let url = provider.endpoint(p)?;
    let mut request = url
        .as_str()
        .into_client_request()
        .map_err(|_| anyhow!("Invalid websocket"))?;
    if provider != Provider::Gemini {
        request.headers_mut().insert(
            "Authorization",
            format!("Bearer {}", p.key)
                .parse()
                .map_err(|_| anyhow!("Invalid credential"))?,
        );
    }
    let (mut ws, _) = connect_async(request)
        .await
        .map_err(|_| anyhow!("Realtime provider unavailable"))?;
    let settings = rt.settings();
    let voice = match value(&settings, "Voice") {
        "af_sarah" | "default" => "",
        v => v,
    };
    let setup = provider.setup(p, voice, &cascade::instructions(rt), cascade::tools(rt));
    write(&mut ws, setup).await?;
    loop {
        let msg = read(&mut ws).await?;
        if msg["type"] == "session.updated" || msg["setupComplete"].is_object() {
            return Ok(ws);
        }
    }
}

#[derive(Default)]
struct Live {
    input_id: String,
    input: String,
    expecting: bool,
    turn: Option<Turn>,
    session: Option<cascade::Session>,
    response: String,
    retired: VecDeque<String>,
    audio: Vec<f32>,
    has_audio: bool,
    caption: String,
    calls: BTreeMap<String, (String, Value)>,
    done: bool,
    waiting: bool,
}
struct ToolsDone {
    id: u64,
    session: cascade::Session,
    outputs: Vec<Value>,
}
impl Live {
    fn retire(&mut self) {
        if !self.response.is_empty() {
            self.retired.push_back(std::mem::take(&mut self.response));
            if self.retired.len() > 64 {
                self.retired.pop_front();
            }
        }
        self.audio.clear();
        self.has_audio = false;
        self.caption.clear();
        self.calls.clear();
        self.done = false;
    }
    fn clear(&mut self) {
        self.retire();
        self.expecting = false;
        self.waiting = false;
        self.input.clear();
        self.input_id.clear();
        self.turn = None;
        self.session = None;
    }
    fn start(&mut self, voice: &Voice, rt: &Runtime, mic: u64, id: &str) -> Result<()> {
        self.clear();
        let mut s = voice.0.state.lock();
        ensure!(s.mic_is(mic), "Microphone closed");
        s.interrupt(rt, false)?;
        s.phase = "hearing";
        rt.changed();
        self.expecting = true;
        self.input_id = id.to_owned();
        Ok(())
    }
    fn commit(&mut self, voice: &Voice, rt: &Runtime, mic: u64) -> Result<()> {
        if !self.expecting {
            return Ok(());
        }
        if self.input.trim().is_empty() {
            self.clear();
            voice.mic_phase(rt, mic, "listening", "");
            return Ok(());
        }
        self.expecting = false;
        let text = self.input.trim().to_owned();
        self.turn = Some(voice.begin(rt, Some((&text, false)), Some(mic), false)?);
        self.session = Some(cascade::Session::new(text));
        Ok(())
    }
    fn audio(&mut self, b64: &str) -> Result<()> {
        let pcm = decode_pcm(&STANDARD.decode(b64)?)?;
        self.audio.extend(pcm);
        ensure!(self.audio.len() <= 24000 * 30, "Missing input transcript");
        Ok(())
    }
    fn call(&mut self, c: &Value) -> Result<()> {
        let id = fallback(value(c, "call_id"), value(c, "id"));
        let name = value(c, "name");
        if !id.is_empty() && !name.is_empty() {
            let args = if let Some(data) = c["arguments"].as_str() {
                super::proposal::arguments(data)?
            } else {
                c["args"].clone()
            };
            let call = (name.to_owned(), args);
            if let Some(old) = self.calls.get(id) {
                ensure!(old == &call, "Inconsistent tool identity")
            }
            self.calls.insert(id.to_owned(), call);
            ensure!(self.calls.len() <= 8, "Too many simultaneous requests");
        }
        Ok(())
    }
    fn compatible(&mut self, event: &Value, voice: &Voice, rt: &Runtime, mic: u64) -> Result<()> {
        let item = value(event, "item_id");
        let kind = value(event, "type");
        match kind {
            "input_audio_buffer.speech_started" => self.start(voice, rt, mic, item)?,
            "input_audio_buffer.speech_stopped" if self.expecting => {
                voice.mic_phase(rt, mic, "thinking", "")
            }
            "conversation.item.input_audio_transcription.delta"
            | "conversation.item.input_audio_transcription.text"
                if self.expecting && !item.is_empty() && self.input_id == item =>
            {
                if event["text"].is_string() || event["stash"].is_string() {
                    self.input = format!("{}{}", value(event, "text"), value(event, "stash"));
                } else {
                    self.input.push_str(value(event, "delta"));
                }
                voice.mic_phase(rt, mic, "hearing", &self.input);
            }
            "conversation.item.input_audio_transcription.completed"
                if self.expecting && !item.is_empty() && self.input_id == item =>
            {
                self.input = value(event, "transcript").to_owned();
                self.commit(voice, rt, mic)?;
            }
            "conversation.item.input_audio_transcription.failed"
            | "conversation.item.ambient_audio_transcription.completed"
                if self.expecting
                    && (self.input_id == item
                        || (item.is_empty()
                            && kind
                                == "conversation.item.ambient_audio_transcription.completed")) =>
            {
                self.clear();
                voice.mic_phase(rt, mic, "listening", "");
            }
            _ if !self.expecting && self.turn.is_none() || self.waiting => (),
            _ => {
                let id = fallback(value(event, "response_id"), value(&event["response"], "id"));
                if id.is_empty() || self.retired.iter().any(|old| old == id) {
                    return Ok(());
                }
                if self.response.is_empty() {
                    self.response = id.to_owned()
                }
                if id != self.response {
                    return Ok(());
                }
                match kind {
                    "response.output_audio.delta" | "response.audio.delta" => {
                        self.audio(value(event, "delta"))?
                    }
                    "response.output_audio_transcript.delta"
                    | "response.audio_transcript.delta"
                    | "response.output_text.delta"
                    | "response.text.delta" => self.caption.push_str(value(event, "delta")),
                    "response.function_call_arguments.done" => self.call(event)?,
                    "response.output_item.done" if event["item"]["type"] == "function_call" => {
                        self.call(&event["item"])?
                    }
                    "response.done" => {
                        if !matches!(value(&event["response"], "status"), "" | "completed") {
                            if let Some(t) = self.turn.take() {
                                t.finish(Some("Realtime reply interrupted"))
                            }
                            self.clear();
                            return Ok(());
                        }
                        for item in event["response"]["output"].as_array().into_iter().flatten() {
                            if item["type"] == "function_call" {
                                self.call(item)?;
                            }
                        }
                        self.done = true;
                    }
                    _ => (),
                }
            }
        }
        Ok(())
    }
    fn gemini(&mut self, event: &Value, voice: &Voice, rt: &Runtime, mic: u64) -> Result<()> {
        let c = &event["serverContent"];
        let input = &c["inputTranscription"];
        if c["interrupted"] == true || event["toolCallCancellation"].is_object() {
            self.clear();
            let mut s = voice.0.state.lock();
            if s.mic_is(mic) {
                s.interrupt(rt, false)?;
                rt.changed();
            }
        }
        if event["voiceActivity"]["type"] == "ACTIVITY_START"
            || input.is_object() && !self.expecting && self.turn.is_none()
        {
            self.start(voice, rt, mic, "")?;
        }
        if self.expecting && input.is_object() {
            self.input.push_str(value(input, "text"));
            voice.mic_phase(rt, mic, "hearing", &self.input);
        }
        if self.expecting
            && (input["finished"] == true
                || c["modelTurn"].is_object()
                || c["outputTranscription"].is_object()
                || event["toolCall"].is_object())
        {
            self.commit(voice, rt, mic)?;
        }
        if self.turn.is_none() || self.waiting {
            return Ok(());
        }
        self.caption
            .push_str(value(&c["outputTranscription"], "text"));
        for part in c["modelTurn"]["parts"].as_array().into_iter().flatten() {
            if part["thought"] == true {
                continue;
            }
            if let Some(data) = part["inlineData"]["data"].as_str() {
                self.audio(data)?
            } else if !c["outputTranscription"].is_object() {
                self.caption.push_str(value(part, "text"));
            }
        }
        for call in event["toolCall"]["functionCalls"]
            .as_array()
            .into_iter()
            .flatten()
        {
            self.call(call)?
        }
        self.done = c["turnComplete"] == true || !self.calls.is_empty();
        Ok(())
    }
    fn advance(&mut self, provider: Provider, send: &mpsc::Sender<ToolsDone>) -> Result<()> {
        ensure!(
            self.input.len() <= 128 * 1024 && self.caption.len() <= 256 * 1024,
            "Oversized realtime turn"
        );
        let Some(turn) = self.turn.clone() else {
            return Ok(());
        };
        if turn.stop.is_cancelled() {
            self.clear();
            return Ok(());
        }
        if self.waiting {
            return Ok(());
        }
        if !self.audio.is_empty() && self.calls.is_empty() {
            turn.play_chunk(&self.audio)?;
            self.audio.clear();
            self.has_audio = true;
        }
        if !self.done {
            return Ok(());
        }
        let mut session = self
            .session
            .take()
            .ok_or_else(|| anyhow!("Missing tool session"))?;
        if !self.calls.is_empty() {
            let calls = std::mem::take(&mut self.calls);
            let alone = calls.len() == 1;
            let tx = send.clone();
            if self.has_audio {
                turn.rt.host().flush();
            }
            self.retire();
            self.waiting = true;
            let jobs = turn.voice.0.jobs.clone();
            jobs.spawn(async move{
                let mut outputs=vec![];
                for (id,(name,args)) in calls{
                    let data=match session.run(&turn,&id,&name,args,alone).await{
                        Ok(v)=>v,Err(_)=>json!({"error":"unverified","recovery":"stop"})
                    };
                    if turn.stop.is_cancelled(){return}
                    outputs.push(if provider==Provider::Gemini{
                        json!({"id":id,"name":name,"response":if data.is_object(){data}else{json!({"result":data})}})
                    }else{
                        json!({"type":"conversation.item.create","item":{"type":"function_call_output","call_id":id,"output":data.to_string()}})
                    });
                }
                let _=tx.send(ToolsDone{id:turn.id,session,outputs}).await;
            });
        } else {
            if !self.caption.trim().is_empty() {
                turn.caption(self.caption.trim(), session.actions)?;
            }
            if self.has_audio {
                let jobs = turn.voice.0.jobs.clone();
                jobs.spawn(async move {
                    let played =
                        tokio::select! {biased;_=turn.stop.cancelled()=>return,r=turn.drain()=>r};
                    turn.finish(played.is_err().then_some("Realtime playback incomplete"));
                });
            } else {
                turn.finish(self.caption.is_empty().then_some("Empty realtime reply"));
            }
            self.clear();
        }
        Ok(())
    }
}

pub(super) async fn run(voice: &Voice, rt: &Runtime, mic: u64, p: &Profile) -> Result<()> {
    let provider = Provider::of(p)?;
    let mut ws = timeout(Duration::from_secs(15), open(provider, p, rt)).await??;
    let mut audio = rt.host().start_mic().await?;
    let (tx, mut commands) = mpsc::channel(16);
    let (send, mut done) = mpsc::channel::<ToolsDone>(4);
    {
        let mut s = voice.0.state.lock();
        let m = s
            .mic
            .as_mut()
            .filter(|m| m.id == mic)
            .ok_or_else(|| anyhow!("Microphone closed"))?;
        m.commands = Some(tx);
    }
    voice.mic_phase(rt, mic, "listening", "");
    let mut live = Live::default();
    loop {
        tokio::select! {
            command=commands.recv()=>match command{
                Some(Command::Cancel)=>{
                    if live.turn.is_some()||live.expecting{
                        let cancel=if provider==Provider::Gemini{json!({"clientContent":{"turnComplete":false}})}else{json!({"type":"response.cancel"})};
                        write(&mut ws,cancel).await?;
                    }
                    live.clear()
                }
                Some(Command::Text(turn,text))=>{
                    if !turn.stop.is_cancelled(){
                        live.clear();
                        for event in provider.text(&text){write(&mut ws,event).await?}
                        live.turn=Some(turn);live.session=Some(cascade::Session::new(text));
                    }
                }
                None=>return Ok(())
            },
            pcm=audio.recv()=>{
                let Some(pcm)=pcm else{bail!("Microphone unavailable")};
                if !pcm.is_empty(){write(&mut ws,provider.input(&pcm)?).await?}
            },
            Some(batch)=done.recv()=>{
                if live.turn.as_ref().is_some_and(|t|t.id==batch.id&&!t.stop.is_cancelled()){
                    if provider==Provider::Gemini{write(&mut ws,json!({"toolResponse":{"functionResponses":batch.outputs}})).await?}
                    else{
                        for output in batch.outputs{write(&mut ws,output).await?}
                        write(&mut ws,json!({"type":"response.create"})).await?;
                    }
                    live.waiting=false;live.session=Some(batch.session);
                }
            },
            msg=read(&mut ws)=>{
                let msg=msg?;
                if provider==Provider::Gemini{live.gemini(&msg,voice,rt,mic)?}
                else{live.compatible(&msg,voice,rt,mic)?}
                live.advance(provider,&send)?;
            }
        }
    }
}
#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn protocol_rates_and_tool_shapes() {
        let p = Profile {
            model: "model".into(),
            ..Default::default()
        };
        let tool =
            json!({"type":"function","function":{"name":"read","parameters":{"type":"object"}}});
        let setup = Provider::OpenAi.setup(&p, "", "instructions", vec![tool.clone()]);
        assert_eq!(setup["session"]["audio"]["input"]["format"]["rate"], 24000);
        assert_eq!(setup["session"]["tools"][0]["name"], "read");
        assert_eq!(
            Provider::Dash.setup(&p, "", "", vec![tool.clone()])["session"]["tools"][0],
            tool
        );
        assert_eq!(
            Provider::Gemini.setup(&p, "", "", vec![tool])["setup"]["tools"][0]["functionDeclarations"]
                [0]["parametersJsonSchema"]["type"],
            "object"
        );
        let samples = [0.1; 320];
        for (provider, bytes) in [(Provider::OpenAi, 960), (Provider::Dash, 640)] {
            let msg = provider.input(&samples).unwrap();
            assert_eq!(STANDARD.decode(value(&msg, "audio")).unwrap().len(), bytes);
        }
    }
    #[test]
    fn rejects_unencrypted_remote_socket() {
        let p = Profile {
            base_url: "http://example.com".into(),
            ..Default::default()
        };
        assert!(Provider::OpenAi.endpoint(&p).is_err());
        let p = Profile {
            base_url: "https://dashscope.aliyuncs.com/compatible-mode/v1".into(),
            ..Default::default()
        };
        assert_eq!(
            Provider::Dash.endpoint(&p).unwrap().path(),
            "/api-ws/v1/realtime"
        );
    }
}
