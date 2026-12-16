use gloo_timers::future::TimeoutFuture;
use js_sys::{Function, Uint8Array};
use tokio::sync::mpsc;
use vnc::{PixelFormat, VncConnector, VncEncoding, VncEvent, VncVersion, X11Event};
use wasm_bindgen::prelude::*;
use wasm_bindgen_futures::spawn_local;
use ws_stream_wasm::WsMeta;

// Install the panic hook once at module startup.
// 模块启动时安装一次 panic 钩子。
#[wasm_bindgen(start)]
pub fn init_panic_hook() {
    console_error_panic_hook::set_once();
}

// VncHandle owns the VNC client and the bounded input queue.
// VncHandle 持有 VNC 客户端与有界输入队列。
#[wasm_bindgen]
pub struct VncHandle {
    // sender forwards browser input to the VNC event loop.
    // sender 将浏览器输入转发给 VNC 事件循环。
    sender: mpsc::Sender<X11Event>,
    // vnc is the live VNC client.
    // vnc 是活动的 VNC 客户端。
    vnc: vnc::VncClient,
    // meta keeps the WebSocket transport alive for the client lifetime.
    // meta 在客户端生命周期内保持 WebSocket 传输存活。
    meta: WsMeta,
}

#[wasm_bindgen]
impl VncHandle {
    // Send one key press or release using an X11 keysym.
    // 使用 X11 keysym 发送一次按键或释放事件。
    pub async fn send_key(&self, keysym: u32, down: bool) -> Result<(), JsValue> {
        self.sender
            .send(X11Event::KeyEvent((keysym, down).into()))
            .await
            .map_err(|e| JsValue::from_str(&e.to_string()))
    }

    // Send a pointer position with the current button mask.
    // 使用当前按钮掩码发送指针位置。
    pub async fn send_pointer(&self, x: u16, y: u16, mask: u8) -> Result<(), JsValue> {
        let event: vnc::ClientMouseEvent = (x, y, mask).into();
        self.sender
            .send(X11Event::PointerEvent(event))
            .await
            .map_err(|e| JsValue::from_str(&e.to_string()))
    }

    // Send clipboard text; RFB clipboard is Latin-1 only.
    // 发送剪贴板文本；RFB 剪贴板仅支持 Latin-1。
    pub async fn send_text(&self, text: String) -> Result<(), JsValue> {
        if text.chars().any(|c| c as u32 > 0xff) {
            return Err(JsValue::from_str("VNC clipboard only supports Latin-1"));
        }
        self.sender
            .send(X11Event::CopyText(text))
            .await
            .map_err(|e| JsValue::from_str(&e.to_string()))
    }

    // Close the VNC client asynchronously.
    // 异步关闭 VNC 客户端。
    pub fn disconnect(&self) {
        let vnc = self.vnc.clone();
        spawn_local(async move {
            let _ = vnc.close().await;
        });
    }
}

// Start a VNC session over an authenticated WebSocket.
// 通过已认证 WebSocket 启动 VNC 会话。
#[wasm_bindgen]
pub async fn start(
    url: String,
    otp: String,
    password: String,
    on_resize: Function,
    on_raw: Function,
    on_copy: Function,
    on_jpeg: Function,
    on_clipboard: Function,
    on_error: Function,
) -> Result<VncHandle, JsValue> {
    let auth_proto = format!("icon-auth.{}", otp);
    let (meta, ws) = WsMeta::connect(&url, Some(vec!["icon-remote-vnc.v1", auth_proto.as_str()]))
        .await
        .map_err(|e| JsValue::from_str(&e.to_string()))?;
    let io = ws.into_io();
    let vnc = VncConnector::new(io)
        .set_auth_method(async move { Ok(password) })
        .add_encoding(VncEncoding::Tight)
        .add_encoding(VncEncoding::Zrle)
        .add_encoding(VncEncoding::CopyRect)
        .add_encoding(VncEncoding::DesktopSizePseudo)
        .add_encoding(VncEncoding::Raw)
        .allow_shared(true)
        .set_pixel_format(PixelFormat::rgba())
        .set_version(VncVersion::RFB38)
        .build()
        .map_err(|e| JsValue::from_str(&e.to_string()))?
        .try_start()
        .await
        .map_err(|e| JsValue::from_str(&e.to_string()))?
        .finish()
        .map_err(|e| JsValue::from_str(&e.to_string()))?;
    let (sender, mut receiver) = mpsc::channel::<X11Event>(4096);
    let loop_vnc = vnc.clone();
    spawn_local(async move {
        loop {
            match loop_vnc.poll_event().await {
                Ok(Some(event)) => {
                    if handle_event(event, &on_resize, &on_raw, &on_copy, &on_jpeg, &on_clipboard, &on_error).is_err() {
                        break;
                    }
                }
                Ok(None) => {
                    TimeoutFuture::new(16).await;
                    let _ = loop_vnc.input(X11Event::Refresh).await;
                }
                Err(err) => {
                    let _ = on_error.call1(&JsValue::NULL, &JsValue::from_str(&err.to_string()));
                    break;
                }
            }
            while let Ok(event) = receiver.try_recv() {
                if loop_vnc.input(event).await.is_err() {
                    break;
                }
            }
        }
    });
    Ok(VncHandle { sender, vnc, meta })
}

// Dispatch one VNC event to the JavaScript callback that owns its rendering.
// 将一个 VNC 事件分发给负责渲染的 JavaScript 回调。
fn handle_event(
    event: VncEvent,
    on_resize: &Function,
    on_raw: &Function,
    on_copy: &Function,
    on_jpeg: &Function,
    on_clipboard: &Function,
    on_error: &Function,
) -> Result<(), JsValue> {
    match event {
        VncEvent::SetResolution(screen) => {
            on_resize.call2(&JsValue::NULL, &JsValue::from(screen.width), &JsValue::from(screen.height))?;
        }
        VncEvent::RawImage(rect, data) => {
            let array = Uint8Array::from(data.as_slice());
            on_raw.call5(&JsValue::NULL, &JsValue::from(rect.x), &JsValue::from(rect.y),
                &JsValue::from(rect.width), &JsValue::from(rect.height), &array)?;
        }
        VncEvent::Copy(dst, src) => {
            on_copy.call6(&JsValue::NULL, &JsValue::from(dst.x), &JsValue::from(dst.y),
                &JsValue::from(dst.width), &JsValue::from(dst.height), &JsValue::from(src.x), &JsValue::from(src.y))?;
        }
        VncEvent::JpegImage(rect, data) => {
            let array = Uint8Array::from(data.as_slice());
            on_jpeg.call5(&JsValue::NULL, &JsValue::from(rect.x), &JsValue::from(rect.y),
                &JsValue::from(rect.width), &JsValue::from(rect.height), &array)?;
        }
        VncEvent::Text(text) => {
            on_clipboard.call1(&JsValue::NULL, &JsValue::from_str(&text))?;
        }
        VncEvent::Error(message) => {
            on_error.call1(&JsValue::NULL, &JsValue::from_str(&message))?;
        }
        _ => {}
    }
    Ok(())
}
