import {
  gridProgramCID, gridISACID, gridRoleCID, gridTargetCID, gridStepProtocolCID,
  gridReduceWithLimits,
} from "./role.mjs";

const encoder = new TextEncoder();
const decoder = new TextDecoder("utf-8", {fatal: true});
const requestMagic = encoder.encode("GSTEPQ0\n");
const responseMagic = encoder.encode("GSTEPR0\n");

class Reader {
  constructor(input) {
    this.input = input;
    this.view = new DataView(input.buffer, input.byteOffset, input.byteLength);
    this.offset = 0;
  }
  need(count) {
    if (count < 0 || this.offset + count > this.input.length) throw new Error("truncated-request");
  }
  magic(value) {
    this.need(value.length);
    for (let index = 0; index < value.length; index++) if (this.input[this.offset + index] !== value[index]) throw new Error("invalid-magic");
    this.offset += value.length;
  }
  byte() { this.need(1); return this.input[this.offset++]; }
  u32() { this.need(4); const value = this.view.getUint32(this.offset, false); this.offset += 4; return value; }
  u64() { this.need(8); const value = this.view.getBigUint64(this.offset, false); this.offset += 8; return value; }
  i64() { this.need(8); const value = this.view.getBigInt64(this.offset, false); this.offset += 8; return value; }
  bytes() { const count = this.u32(); this.need(count); const value = this.input.slice(this.offset, this.offset + count); this.offset += count; return value; }
  text() { return decoder.decode(this.bytes()); }
  value() {
    const tag = this.byte();
    switch (tag) {
      case 0: return {kind: "null", bool: false, int: "0", text: "", bytes: "", cid: "", list: []};
      case 1: {
        const value = this.byte();
        if (value > 1) throw new Error("noncanonical-bool");
        return {kind: "bool", bool: value === 1, int: "0", text: "", bytes: "", cid: "", list: []};
      }
      case 2: return {kind: "int64", bool: false, int: String(this.i64()), text: "", bytes: "", cid: "", list: []};
      case 3: return {kind: "text", bool: false, int: "0", text: this.text(), bytes: "", cid: "", list: []};
      case 4: return {kind: "bytes", bool: false, int: "0", text: "", bytes: bytesToBase64(this.bytes()), cid: "", list: []};
      case 5: return {kind: "cid", bool: false, int: "0", text: "", bytes: "", cid: this.text(), list: []};
      case 6: {
        const count = this.u32();
        if (count > this.input.length - this.offset) throw new Error("invalid-list-count");
        const list = [];
        for (let index = 0; index < count; index++) list.push(this.value());
        return {kind: "list", bool: false, int: "0", text: "", bytes: "", cid: "", list};
      }
      default: throw new Error("unknown-value-tag");
    }
  }
  state() {
    const count = this.u32();
    if (count > this.input.length - this.offset) throw new Error("invalid-map-count");
    const data = {};
    let previous;
    for (let index = 0; index < count; index++) {
      const key = this.text();
      const encoded = encoder.encode(key);
      if (previous !== undefined && compareBytes(previous, encoded) >= 0) throw new Error("unsorted-state-keys");
      previous = encoded;
      data[key] = this.value();
    }
    const stackCount = this.u32();
    if (stackCount > this.input.length - this.offset) throw new Error("invalid-stack-count");
    const stack = [];
    for (let index = 0; index < stackCount; index++) stack.push(this.value());
    return {data, stack};
  }
  finish() { if (this.offset !== this.input.length) throw new Error("trailing-request-bytes"); }
}

class Writer {
  constructor() { this.parts = []; this.length = 0; }
  raw(value) { this.parts.push(value); this.length += value.length; }
  byte(value) { this.raw(Uint8Array.of(value)); }
  u32(value) { const data = new Uint8Array(4); new DataView(data.buffer).setUint32(0, value, false); this.raw(data); }
  u64(value) { const data = new Uint8Array(8); new DataView(data.buffer).setBigUint64(0, BigInt(value), false); this.raw(data); }
  i64(value) { const data = new Uint8Array(8); new DataView(data.buffer).setBigInt64(0, BigInt(value), false); this.raw(data); }
  bytes(value) { this.u32(value.length); this.raw(value); }
  text(value) { this.bytes(encoder.encode(value)); }
  value(input) {
    const value = input ?? {kind: "null"};
    switch (value.kind || "null") {
      case "null": this.byte(0); break;
      case "bool": this.byte(1); this.byte(value.bool ? 1 : 0); break;
      case "int64": this.byte(2); this.i64(value.int); break;
      case "text": this.byte(3); this.text(value.text ?? ""); break;
      case "bytes": this.byte(4); this.bytes(base64ToBytes(value.bytes ?? "")); break;
      case "cid": this.byte(5); this.text(value.cid ?? ""); break;
      case "list":
        this.byte(6); this.u32((value.list ?? []).length);
        for (const item of value.list ?? []) this.value(item);
        break;
      default: throw new Error("unknown-result-value-kind");
    }
  }
  state(state) {
    const keys = Object.keys(state.data ?? {}).sort((left, right) => compareBytes(encoder.encode(left), encoder.encode(right)));
    this.u32(keys.length);
    for (const key of keys) { this.text(key); this.value(state.data[key]); }
    this.u32((state.stack ?? []).length);
    for (const value of state.stack ?? []) this.value(value);
  }
  finish() {
    const result = new Uint8Array(this.length);
    let offset = 0;
    for (const part of this.parts) { result.set(part, offset); offset += part.length; }
    return result;
  }
}

function compareBytes(left, right) {
  const count = Math.min(left.length, right.length);
  for (let index = 0; index < count; index++) if (left[index] !== right[index]) return left[index] - right[index];
  return left.length - right.length;
}

function bytesToBase64(value) {
  let binary = "";
  for (const byte of value) binary += String.fromCharCode(byte);
  return btoa(binary).replaceAll("=", "");
}

function base64ToBytes(value) {
  const padded = value + "=".repeat((4 - value.length % 4) % 4);
  const binary = atob(padded);
  return Uint8Array.from(binary, (character) => character.charCodeAt(0));
}

function identityResult(status, code) {
  return {
    protocol: gridStepProtocolCID, program: gridProgramCID, isa: gridISACID,
    role: gridRoleCID, target: gridTargetCID, status, code,
  };
}

function encodeResult(result) {
  const writer = new Writer();
  writer.raw(responseMagic);
  for (const value of [result.protocol, result.program, result.isa, result.role, result.target]) writer.text(value);
  const statuses = {"ok": 0, "wrong-role": 1, "trap": 2, "limit": 3, "launcher-error": 4};
  if (!(result.status in statuses)) throw new Error("unknown-result-status");
  writer.byte(statuses[result.status]);
  writer.text(result.code ?? "");
  if (result.status === "ok") {
    writer.state(result.state);
    for (const value of [result.action, result.next, result.roleValue, result.sideEffect, result.payload, result.result]) writer.value(value);
  }
  return writer.finish();
}

function fail(code, error) {
  return encodeResult(identityResult("launcher-error", `${code}: ${String(error?.message ?? error)}`));
}

export function runTargetStep(input) {
  let request;
  try {
    const reader = new Reader(input);
    reader.magic(requestMagic);
    request = {
      protocol: reader.text(), program: reader.text(), isa: reader.text(), role: reader.text(), target: reader.text(), pc: reader.text(),
      limits: {
        maxOpcodeFuel: reader.u64(), maxOpcodeSteps: reader.u64(), maxSegmentSteps: reader.u64(),
        maxInputBytes: reader.u64(), maxStateBytes: reader.u64(), maxOutputBytes: reader.u64(),
      },
      state: reader.state(),
    };
    reader.finish();
  } catch (error) {
    return fail("malformed-request", error);
  }
  try {
    if (request.protocol !== gridStepProtocolCID || request.program !== gridProgramCID || request.isa !== gridISACID ||
        request.role !== gridRoleCID || request.target !== gridTargetCID) return fail("identity-mismatch", "request identities do not match generated role");
    if (BigInt(input.length) > request.limits.maxInputBytes) return encodeResult({...identityResult("limit", "input-bytes")});
    const reduced = gridReduceWithLimits(request.pc, request.state, request.limits);
    const result = {
      ...identityResult(reduced.status, reduced.code ?? ""), state: reduced.state,
      action: reduced.action, next: reduced.next, roleValue: reduced.role,
      sideEffect: reduced.sideEffect, payload: reduced.payload, result: reduced.result,
    };
    let encoded = encodeResult(result);
    if (BigInt(encoded.length) > request.limits.maxOutputBytes && result.status !== "limit") {
      encoded = encodeResult(identityResult("limit", "output-bytes"));
    }
    return encoded;
  } catch (error) {
    return fail("launcher", error);
  }
}
