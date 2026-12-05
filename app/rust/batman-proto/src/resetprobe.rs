//! "Has this node been reset to factory?" — one probe on one connection, sans-IO (docs/design/255-owner-reset.md
//! §3.6). An OK to `reset` is not proof, and neither is an advertisement that says "unclaimed" with the same last
//! four characters: the phone removes its node record only after ALL of these held on one connection:
//!   1. the unclaimed handshake (NX) completed with the prologue carrying this node's FULL device id;
//!   2. the node_cert passes `verify_pinned` against the certificate pinned at claim time, and names this device id;
//!   3. `id/prove` verified: the key the certificate gives signed this connection's h.
//! Nothing else is sent and nothing is stored; the caller closes the connection at the end, whatever the end is.
//! The caller runs the timers (handshake 10 s, idle 30 s) and reports a timeout or a lost connection as "not proven".

use crate::cbor::Value;
use crate::conn::{self, Conn};
use crate::envelope::Outcome;
use crate::frame::{self, Reassembler};
use crate::nodecert;
use crate::noise;

pub struct Input {
    /// the full device id of the node record
    pub device_id: String,
    /// node record key 4: the certificate pinned at claim time
    pub pinned_dac_der: Vec<u8>,
    /// min(CTRL key 3, MTU - 3)
    pub frame_limit: usize,
}

#[derive(Debug, PartialEq)]
pub enum End {
    /// the three evidences held: this node is in the factory state
    Proven,
    /// msg2 did not decrypt: not this node, or not answering as unclaimed. No conclusion.
    Msg2Undecryptable,
    /// the certificate is not the pinned one (or is malformed), or the proof is wrong: not this node
    CertRejected(nodecert::Error),
    /// the node did not answer id/prove with a signature (busy, over its quota): no conclusion, try again
    ProveRefused(Outcome),
    /// a frame or transport failure: no conclusion
    Broken(String),
}

#[derive(Debug, PartialEq)]
pub enum Action {
    Write(Vec<Vec<u8>>),
    Done(End),
}

enum State {
    Hello { ini: noise::Initiator, rx: Reassembler },
    Prove { conn: Conn, v: nodecert::Verified },
    Over,
}

pub struct Probe {
    input: Input,
    st: State,
}

impl Probe {
    /// The probe and its first action: the msg1 frames.
    pub fn start(input: Input) -> (Probe, Action) {
        let ini = noise::Initiator::new(noise::Mode::Nx, Some(&input.device_id), None);
        let frames = ini.and_then(|mut i| i.msg1().map(|m| (i, m)));
        match frames {
            Ok((ini, m1)) => match frame::split(&m1, input.frame_limit) {
                Ok(f) => {
                    let rx = Reassembler::new(input.frame_limit, conn::MAX_MESSAGE);
                    (Probe { input, st: State::Hello { ini, rx } }, Action::Write(f))
                }
                Err(e) => (Probe { input, st: State::Over }, Action::Done(End::Broken(format!("{e:?}")))),
            },
            Err(e) => (Probe { input, st: State::Over }, Action::Done(End::Broken(format!("{e:?}")))),
        }
    }

    fn end(&mut self, e: End) -> Option<Action> {
        self.st = State::Over;
        Some(Action::Done(e))
    }

    pub fn on_frame(&mut self, f: &[u8]) -> Option<Action> {
        match std::mem::replace(&mut self.st, State::Over) {
            State::Hello { ini, mut rx } => match rx.push(f) {
                Ok(None) => {
                    self.st = State::Hello { ini, rx };
                    None
                }
                Ok(Some(m2)) => self.on_msg2(ini, &m2),
                Err(e) => self.end(End::Broken(format!("{e:?}"))),
            },
            State::Prove { mut conn, v } => match conn.on_frame(f) {
                Ok(None) => {
                    self.st = State::Prove { conn, v };
                    None
                }
                Ok(Some(o)) => self.on_proof(conn, v, o),
                Err(e) => self.end(End::Broken(format!("{e:?}"))),
            },
            State::Over => None,
        }
    }

    fn on_msg2(&mut self, ini: noise::Initiator, m2: &[u8]) -> Option<Action> {
        let (cert, s) = match ini.read_msg2(m2) {
            Ok(x) => x,
            Err(noise::Error::Msg2NotDecryptable) => return self.end(End::Msg2Undecryptable),
            Err(e) => return self.end(End::Broken(format!("{e:?}"))),
        };
        let v = match nodecert::verify_pinned(&cert, &s.rs, &self.input.pinned_dac_der) {
            Ok(v) => v,
            Err(e) => return self.end(End::CertRejected(e)),
        };
        if v.device_id != self.input.device_id {
            return self.end(End::CertRejected(nodecert::Error::DeviceIdMismatch));
        }
        let mut conn = Conn::new(s, self.input.frame_limit);
        match conn.request(nodecert::PROVE, Value::Map(vec![])) {
            Ok((_, f)) => {
                self.st = State::Prove { conn, v };
                Some(Action::Write(f))
            }
            Err(e) => self.end(End::Broken(format!("{e:?}"))),
        }
    }

    fn on_proof(&mut self, conn: Conn, v: nodecert::Verified, o: Outcome) -> Option<Action> {
        if let Outcome::Err { .. } = o {
            return self.end(End::ProveRefused(o));
        }
        if let Err(e) = nodecert::check_proof_answer(&v, &conn.h(), &o) {
            return self.end(End::CertRejected(e));
        }
        self.end(End::Proven)
    }
}
