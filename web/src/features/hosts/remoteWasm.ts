// Remote desktop WASM modules are served as local static assets and loaded on demand.
// 远程桌面 WASM 模块作为本地静态资产提供，并按需加载。

export interface VncHandle {
  send_key(keysym: number, down: boolean): Promise<unknown>
  send_pointer(x: number, y: number, buttons: number): Promise<unknown>
  send_text(text: string): Promise<unknown>
  disconnect(): void
}

export interface VncModule {
  default(): Promise<unknown>
  start(
    url: string,
    otp: string,
    password: string,
    onResize: (width: number, height: number) => void,
    onRaw: (x: number, y: number, width: number, height: number, data: Uint8Array) => void,
    onCopy: (dx: number, dy: number, dw: number, dh: number, sx: number, sy: number) => void,
    onJpeg: (x: number, y: number, width: number, height: number, data: Uint8Array) => void,
    onClipboard: (text: string) => void,
    onError: (message: string) => void,
  ): Promise<VncHandle>
}

export interface RdpDesktopSize {
  readonly __brand?: never
}

export interface RdpInputTransaction {
  addEvent(event: unknown): void
}

export interface RdpSession {
  run(): Promise<unknown>
  applyInputs(transaction: RdpInputTransaction): void
  onClipboardPaste(data: unknown): Promise<unknown>
  resize(width: number, height: number): void
  shutdown(): void
}

export interface RdpBuilder {
  username(value: string): void
  password(value: string): void
  destination(value: string): void
  proxyAddress(value: string): void
  authToken(value: string): void
  desktopSize(value: RdpDesktopSize): void
  renderCanvas(canvas: HTMLCanvasElement): void
  setCursorStyleCallbackContext(context: unknown): void
  setCursorStyleCallback(callback: (kind: string, data: string, hotspotX: number, hotspotY: number) => void): void
  extension(extension: unknown): void
  canvasResizedCallback(callback: (size: { width: number; height: number }) => void): void
  remoteClipboardChangedCallback(callback: (data: RdpClipboardData) => void): void
  forceClipboardUpdateCallback(callback: () => Promise<void>): void
  connect(): Promise<RdpSession>
}

export interface RdpClipboardItem {
  mimeType(): string
  value(): unknown
}

export interface RdpClipboardData {
  isEmpty(): boolean
  items(): RdpClipboardItem[]
  addText(mimeType: string, value: string): void
}

export interface RdpModule {
  default(): Promise<unknown>
  setup(level: string): void
  SessionBuilder: new () => RdpBuilder
  DesktopSize: new (width: number, height: number) => RdpDesktopSize
  Extension: new (name: string, payload?: unknown) => unknown
  InputTransaction: new () => RdpInputTransaction
  ClipboardData: new () => RdpClipboardData
  RotationUnit: { Pixel: unknown }
  DeviceEvent: {
    keyPressed(code: number): unknown
    keyReleased(code: number): unknown
    mouseMove(x: number, y: number): unknown
    mouseButtonPressed(button: number): unknown
    mouseButtonReleased(button: number): unknown
    wheelRotations(vertical: boolean, amount: number, unit: unknown): unknown
  }
}

// loadVncWasm imports the local vnc-rs module. | loadVncWasm 导入本地 vnc-rs 模块。
export async function loadVncWasm(): Promise<VncModule> {
  const url = '/vendor/vnc/icon_vnc_wasm.js'
  return (await import(/* @vite-ignore */ url)) as unknown as VncModule
}

// loadRdpWasm imports the local IronRDP module. | loadRdpWasm 导入本地 IronRDP 模块。
export async function loadRdpWasm(): Promise<RdpModule> {
  const url = '/vendor/ironrdp/rdp_client.js'
  return (await import(/* @vite-ignore */ url)) as unknown as RdpModule
}

// vncKeysym maps a browser KeyboardEvent to an X11 keysym.
// vncKeysym 把浏览器 KeyboardEvent 映射为 X11 keysym。
export function vncKeysym(event: KeyboardEvent): number | null {
  const special: Record<string, number> = {
    Escape: 0xff1b, Tab: 0xff09, Enter: 0xff0d, Backspace: 0xff08, Delete: 0xffff,
    ArrowLeft: 0xff51, ArrowUp: 0xff52, ArrowRight: 0xff53, ArrowDown: 0xff54,
    Home: 0xff50, End: 0xff57, PageUp: 0xff55, PageDown: 0xff56, Insert: 0xff63,
    ShiftLeft: 0xffe1, ShiftRight: 0xffe2, ControlLeft: 0xffe3, ControlRight: 0xffe4,
    AltLeft: 0xffe9, AltRight: 0xffea, MetaLeft: 0xffeb, MetaRight: 0xffec,
    CapsLock: 0xffe5, Space: 0x20, F1: 0xffbe, F2: 0xffbf, F3: 0xffc0, F4: 0xffc1,
    F5: 0xffc2, F6: 0xffc3, F7: 0xffc4, F8: 0xffc5, F9: 0xffc6, F10: 0xffc7,
    F11: 0xffc8, F12: 0xffc9,
  }
  const specialCode = special[event.code]
  if (specialCode !== undefined) return specialCode
  if (event.key && event.key.length === 1) {
    const code = event.key.codePointAt(0)
    if (code === undefined) return null
    return code < 0x100 ? code : 0x01000000 + code
  }
  return null
}

// rdpScancodes maps browser KeyboardEvent.code to PC scancodes used by IronRDP.
// rdpScancodes 把浏览器 KeyboardEvent.code 映射为 IronRDP 使用的 PC 扫描码。
export const rdpScancodes: Record<string, number> = {
  Escape: 0x01, Digit1: 0x02, Digit2: 0x03, Digit3: 0x04, Digit4: 0x05, Digit5: 0x06,
  Digit6: 0x07, Digit7: 0x08, Digit8: 0x09, Digit9: 0x0a, Digit0: 0x0b, Minus: 0x0c,
  Equal: 0x0d, Backspace: 0x0e, Tab: 0x0f, KeyQ: 0x10, KeyW: 0x11, KeyE: 0x12, KeyR: 0x13,
  KeyT: 0x14, KeyY: 0x15, KeyU: 0x16, KeyI: 0x17, KeyO: 0x18, KeyP: 0x19,
  BracketLeft: 0x1a, BracketRight: 0x1b, Enter: 0x1c, ControlLeft: 0x1d,
  KeyA: 0x1e, KeyS: 0x1f, KeyD: 0x20, KeyF: 0x21, KeyG: 0x22, KeyH: 0x23, KeyJ: 0x24,
  KeyK: 0x25, KeyL: 0x26, Semicolon: 0x27, Quote: 0x28, Backquote: 0x29, ShiftLeft: 0x2a,
  Backslash: 0x2b, KeyZ: 0x2c, KeyX: 0x2d, KeyC: 0x2e, KeyV: 0x2f, KeyB: 0x30,
  KeyN: 0x31, KeyM: 0x32, Comma: 0x33, Period: 0x34, Slash: 0x35, ShiftRight: 0x36,
  NumpadMultiply: 0x37, AltLeft: 0x38, Space: 0x39, CapsLock: 0x3a,
  F1: 0x3b, F2: 0x3c, F3: 0x3d, F4: 0x3e, F5: 0x3f, F6: 0x40, F7: 0x41, F8: 0x42,
  F9: 0x43, F10: 0x44, NumLock: 0x45, ScrollLock: 0x46, Numpad7: 0x47, Numpad8: 0x48,
  Numpad9: 0x49, NumpadSubtract: 0x4a, Numpad4: 0x4b, Numpad5: 0x4c, Numpad6: 0x4d,
  NumpadAdd: 0x4e, Numpad1: 0x4f, Numpad2: 0x50, Numpad3: 0x51, Numpad0: 0x52,
  NumpadDecimal: 0x53, F11: 0x57, F12: 0x58, NumpadEnter: 0xe01c, ControlRight: 0xe01d,
  NumpadDivide: 0xe035, PrintScreen: 0xe037, AltRight: 0xe038, Home: 0xe047,
  ArrowUp: 0xe048, PageUp: 0xe049, ArrowLeft: 0xe04b, ArrowRight: 0xe04d, End: 0xe04f,
  ArrowDown: 0xe050, PageDown: 0xe051, Insert: 0xe052, Delete: 0xe053,
  MetaLeft: 0xe05b, MetaRight: 0xe05c, ContextMenu: 0xe05d,
}