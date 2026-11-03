use std::collections::BTreeMap;
use std::io::{Read, Write};

#[path = "role.rs"]
mod gridrole;

type StdResult<T> = std::result::Result<T, String>;

const REQUEST_MAGIC: &[u8] = b"GSTEPQ0\n";
const RESPONSE_MAGIC: &[u8] = b"GSTEPR0\n";
const MAX_WIRE_BYTES: usize = 64 << 20;
const MAX_COLLECTION: u32 = 1 << 20;

struct Request {
    protocol: String,
    program: String,
    isa: String,
    role: String,
    target: String,
    pc: String,
    max_opcode_fuel: u64,
    max_opcode_steps: u64,
    max_input_bytes: u64,
    max_output_bytes: u64,
    state: gridrole::State,
}

struct Reader<'a> {
    data: &'a [u8],
    offset: usize,
}

impl<'a> Reader<'a> {
    fn new(data: &'a [u8], magic: &[u8]) -> StdResult<Self> {
        if data.len() > MAX_WIRE_BYTES {
            return Err(format!("target wire message exceeds {} bytes", MAX_WIRE_BYTES));
        }
        if !data.starts_with(magic) {
            return Err("target wire message has invalid magic".to_string());
        }
        Ok(Self { data, offset: magic.len() })
    }

    fn byte(&mut self) -> StdResult<u8> {
        let value = self.data.get(self.offset).copied()
            .ok_or_else(|| "target wire message is truncated".to_string())?;
        self.offset += 1;
        Ok(value)
    }

    fn u32(&mut self) -> StdResult<u32> {
        let end = self.offset.checked_add(4)
            .ok_or_else(|| "target wire message is truncated".to_string())?;
        let bytes: [u8; 4] = self.data.get(self.offset..end)
            .ok_or_else(|| "target wire message is truncated".to_string())?
            .try_into().map_err(|_| "target wire message is truncated".to_string())?;
        self.offset = end;
        Ok(u32::from_be_bytes(bytes))
    }

    fn u64(&mut self) -> StdResult<u64> {
        let end = self.offset.checked_add(8)
            .ok_or_else(|| "target wire message is truncated".to_string())?;
        let bytes: [u8; 8] = self.data.get(self.offset..end)
            .ok_or_else(|| "target wire message is truncated".to_string())?
            .try_into().map_err(|_| "target wire message is truncated".to_string())?;
        self.offset = end;
        Ok(u64::from_be_bytes(bytes))
    }

    fn blob(&mut self) -> StdResult<Vec<u8>> {
        let length = self.u32()? as usize;
        let end = self.offset.checked_add(length)
            .ok_or_else(|| "target wire message is truncated".to_string())?;
        let value = self.data.get(self.offset..end)
            .ok_or_else(|| "target wire message is truncated".to_string())?
            .to_vec();
        self.offset = end;
        Ok(value)
    }

    fn string(&mut self) -> StdResult<String> {
        String::from_utf8(self.blob()?).map_err(|_| "target wire string is not UTF-8".to_string())
    }

    fn count(&mut self) -> StdResult<usize> {
        let count = self.u32()?;
        if count > MAX_COLLECTION || count as usize > self.data.len().saturating_sub(self.offset) {
            return Err("target wire collection count is invalid".to_string());
        }
        Ok(count as usize)
    }

    fn value(&mut self) -> StdResult<gridrole::Value> {
        match self.byte()? {
            0 => Ok(gridrole::Value::Null),
            1 => match self.byte()? {
                0 => Ok(gridrole::Value::Bool(false)),
                1 => Ok(gridrole::Value::Bool(true)),
                _ => Err("target wire bool is not canonical".to_string()),
            },
            2 => Ok(gridrole::Value::Int(self.u64()? as i64)),
            3 => Ok(gridrole::Value::Text(self.string()?)),
            4 => Ok(gridrole::Value::Bytes(self.blob()?)),
            5 => Ok(gridrole::Value::Cid(self.string()?)),
            6 => {
                let count = self.count()?;
                let mut items = Vec::with_capacity(count);
                for _ in 0..count { items.push(self.value()?); }
                Ok(gridrole::Value::List(items))
            }
            tag => Err(format!("unknown target wire value tag {}", tag)),
        }
    }

    fn state(&mut self) -> StdResult<gridrole::State> {
        let count = self.count()?;
        let mut data = BTreeMap::new();
        let mut previous: Option<String> = None;
        for _ in 0..count {
            let key = self.string()?;
            if previous.as_ref().is_some_and(|value| key <= *value) {
                return Err("target wire state keys are not strictly sorted".to_string());
            }
            let value = self.value()?;
            previous = Some(key.clone());
            data.insert(key, value);
        }
        let stack_count = self.count()?;
        let mut stack = Vec::with_capacity(stack_count);
        for _ in 0..stack_count { stack.push(self.value()?); }
        Ok(gridrole::State { data, stack })
    }

    fn finish(&self) -> StdResult<()> {
        if self.offset == self.data.len() {
            Ok(())
        } else {
            Err("target wire message has trailing bytes".to_string())
        }
    }
}

fn parse_request(data: &[u8]) -> StdResult<Request> {
    let mut reader = Reader::new(data, REQUEST_MAGIC)?;
    let protocol = reader.string()?;
    let program = reader.string()?;
    let isa = reader.string()?;
    let role = reader.string()?;
    let target = reader.string()?;
    let pc = reader.string()?;
    let max_opcode_fuel = reader.u64()?;
    let max_opcode_steps = reader.u64()?;
    let _max_segment_steps = reader.u64()?;
    let max_input_bytes = reader.u64()?;
    let _max_state_bytes = reader.u64()?;
    let max_output_bytes = reader.u64()?;
    let state = reader.state()?;
    reader.finish()?;
    Ok(Request {
        protocol, program, isa, role, target, pc, max_opcode_fuel,
        max_opcode_steps, max_input_bytes, max_output_bytes, state,
    })
}

struct Writer {
    data: Vec<u8>,
}

impl Writer {
    fn new(magic: &[u8]) -> Self { Self { data: magic.to_vec() } }
    fn byte(&mut self, value: u8) { self.data.push(value); }
    fn u32(&mut self, value: u32) { self.data.extend_from_slice(&value.to_be_bytes()); }
    fn u64(&mut self, value: u64) { self.data.extend_from_slice(&value.to_be_bytes()); }

    fn blob(&mut self, value: &[u8]) -> StdResult<()> {
        let length = u32::try_from(value.len()).map_err(|_| "target wire value is too large".to_string())?;
        self.u32(length);
        self.data.extend_from_slice(value);
        Ok(())
    }

    fn string(&mut self, value: &str) -> StdResult<()> { self.blob(value.as_bytes()) }

    fn value(&mut self, value: &gridrole::Value) -> StdResult<()> {
        match value {
            gridrole::Value::Null => self.byte(0),
            gridrole::Value::Bool(value) => { self.byte(1); self.byte(u8::from(*value)); }
            gridrole::Value::Int(value) => { self.byte(2); self.u64(*value as u64); }
            gridrole::Value::Text(value) => { self.byte(3); self.string(value)?; }
            gridrole::Value::Bytes(value) => { self.byte(4); self.blob(value)?; }
            gridrole::Value::Cid(value) => { self.byte(5); self.string(value)?; }
            gridrole::Value::List(items) => {
                if items.len() > MAX_COLLECTION as usize {
                    return Err("target wire list has too many values".to_string());
                }
                self.byte(6);
                self.u32(items.len() as u32);
                for item in items { self.value(item)?; }
            }
        }
        Ok(())
    }

    fn state(&mut self, state: &gridrole::State) -> StdResult<()> {
        if state.data.len() > MAX_COLLECTION as usize || state.stack.len() > MAX_COLLECTION as usize {
            return Err("target wire state has too many values".to_string());
        }
        self.u32(state.data.len() as u32);
        for (key, value) in &state.data {
            self.string(key)?;
            self.value(value)?;
        }
        self.u32(state.stack.len() as u32);
        for value in &state.stack { self.value(value)?; }
        Ok(())
    }

    fn finish(self) -> StdResult<Vec<u8>> {
        if self.data.len() > MAX_WIRE_BYTES {
            Err(format!("target wire message exceeds {} bytes", MAX_WIRE_BYTES))
        } else {
            Ok(self.data)
        }
    }
}

fn status_byte(status: &str) -> StdResult<u8> {
    match status {
        "ok" => Ok(0),
        "wrong-role" => Ok(1),
        "trap" => Ok(2),
        "limit" => Ok(3),
        "launcher-error" => Ok(4),
        _ => Err(format!("unknown target wire status {:?}", status)),
    }
}

fn encode_result(status: &str, code: &str, reduced: Option<&gridrole::Result>) -> StdResult<Vec<u8>> {
    let mut writer = Writer::new(RESPONSE_MAGIC);
    for value in [
        gridrole::GRID_STEP_PROTOCOL_CID, gridrole::GRID_PROGRAM_CID,
        gridrole::GRID_ISA_CID, gridrole::GRID_ROLE_CID, gridrole::GRID_TARGET_CID,
    ] {
        writer.string(value)?;
    }
    writer.byte(status_byte(status)?);
    writer.string(code)?;
    if status == "ok" {
        let value = reduced.ok_or_else(|| "successful target result is missing".to_string())?;
        writer.state(&value.state)?;
        for item in [
            &value.action, &value.next, &value.role, &value.side_effect,
            &value.payload, &value.result,
        ] {
            writer.value(item)?;
        }
    }
    writer.finish()
}

fn launcher_error(code: &str, detail: &str) -> Vec<u8> {
    let message = format!("{}: {}", code, detail);
    encode_result("launcher-error", &message, None).unwrap_or_else(|_| RESPONSE_MAGIC.to_vec())
}

fn execute(input: &[u8]) -> Vec<u8> {
    let request = match parse_request(input) {
        Ok(request) => request,
        Err(error) => return launcher_error("malformed-request", &error),
    };
    if request.protocol != gridrole::GRID_STEP_PROTOCOL_CID
        || request.program != gridrole::GRID_PROGRAM_CID
        || request.isa != gridrole::GRID_ISA_CID
        || request.role != gridrole::GRID_ROLE_CID
        || request.target != gridrole::GRID_TARGET_CID
    {
        return launcher_error("identity-mismatch", "request identities do not match generated role");
    }
    if input.len() as u64 > request.max_input_bytes {
        return encode_result("limit", "input-bytes", None)
            .unwrap_or_else(|error| launcher_error("invalid-result", &error));
    }
    let reduced = gridrole::reduce_with_limits(
        &request.pc,
        request.state,
        gridrole::Limits {
            max_opcode_fuel: request.max_opcode_fuel,
            max_opcode_steps: request.max_opcode_steps,
        },
    );
    let mut output = match encode_result(reduced.status, reduced.code, Some(&reduced)) {
        Ok(output) => output,
        Err(error) => return launcher_error("invalid-result", &error),
    };
    if output.len() as u64 > request.max_output_bytes && reduced.status != "limit" {
        output = encode_result("limit", "output-bytes", None)
            .unwrap_or_else(|error| launcher_error("invalid-result", &error));
    }
    output
}

fn main() {
    let mut input = Vec::new();
    let output = match std::io::stdin().read_to_end(&mut input) {
        Ok(_) => execute(&input),
        Err(error) => launcher_error("read-request", &error.to_string()),
    };
    let _ = std::io::stdout().write_all(&output);
}
