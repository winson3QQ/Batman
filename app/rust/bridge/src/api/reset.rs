//! 「恢復出廠設定」: the check that a node really forgot its owner (docs/design/255-owner-reset.md §3.6). One
//! `ResetProbe` per connection to a node that advertises as unclaimed with this node's last four characters. The
//! phone's node record may be removed only after a step with `proven`: the unclaimed handshake bound to the full
//! device id, the certificate pinned at claim time, and id/prove over this connection (batman_proto::resetprobe).
//! Nothing is written to the node and nothing is stored on the phone here.

use batman_proto::resetprobe::{Action, End, Input, Probe};

use super::owner::parse_record;

pub struct ProbeStep {
    /// write these to RX in order (empty when `done`)
    pub frames: Vec<Vec<u8>>,
    /// the probe is over: close the connection
    pub done: bool,
    /// the three evidences held: this is the node of the record, in the factory state
    pub proven: bool,
    /// why it ended without proof, for the log only (no node data): "" while not done or when proven
    pub why: String,
}

#[flutter_rust_bridge::frb(opaque)]
pub struct ResetProbe {
    p: Probe,
}

fn step(a: Action) -> ProbeStep {
    match a {
        Action::Write(frames) => ProbeStep { frames, done: false, proven: false, why: String::new() },
        Action::Done(End::Proven) => ProbeStep { frames: vec![], done: true, proven: true, why: String::new() },
        Action::Done(e) => {
            let why = match e {
                End::Proven => "",
                End::Msg2Undecryptable => "handshake",
                End::CertRejected(_) => "certificate",
                End::ProveRefused(_) => "proof refused",
                End::Broken(_) => "broken",
            };
            ProbeStep { frames: vec![], done: true, proven: false, why: why.into() }
        }
    }
}

impl ResetProbe {
    /// `record_plain`: the node record of the node that was asked to reset (its device id and pinned certificate).
    #[flutter_rust_bridge::frb(sync)]
    pub fn start(record_plain: Vec<u8>, frame_limit: u32) -> Result<(ResetProbe, ProbeStep), String> {
        let rec = parse_record(&record_plain)?;
        let (p, a) = Probe::start(Input { device_id: rec.device_id, pinned_dac_der: rec.dac_der, frame_limit: frame_limit as usize });
        Ok((ResetProbe { p }, step(a)))
    }

    #[flutter_rust_bridge::frb(sync)]
    pub fn on_frame(&mut self, frame: Vec<u8>) -> Option<ProbeStep> {
        self.p.on_frame(&frame).map(step)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use batman_proto::cbor::{self, Value};

    fn record(id: &str) -> Vec<u8> {
        cbor::encode(&Value::Map(vec![
            (Value::Uint(1), Value::Text(id.into())),
            (Value::Uint(4), Value::Bytes(vec![0x30, 0x03, 1, 2, 3])),
            (Value::Uint(5), Value::Bytes(vec![7; 32])),
        ]))
    }

    /// The step never says `proven` unless the probe ended `Proven`; a record that does not parse starts nothing.
    #[test]
    fn only_proven_is_proven() {
        for e in [
            End::Msg2Undecryptable,
            End::CertRejected(batman_proto::nodecert::Error::NotPinned),
            End::ProveRefused(batman_proto::envelope::Outcome::Err { code: 7, detail: Value::Map(vec![]) }),
            End::Broken("x".into()),
        ] {
            let s = step(Action::Done(e));
            assert!(s.done && !s.proven && !s.why.is_empty() && s.frames.is_empty());
        }
        let s = step(Action::Done(End::Proven));
        assert!(s.done && s.proven);
        let s = step(Action::Write(vec![vec![1]]));
        assert!(!s.done && !s.proven && s.frames.len() == 1);
        assert!(ResetProbe::start(vec![0xff], 244).is_err());
    }

    /// The first step is the handshake's first message; garbage in answer ends without proof.
    #[test]
    fn start_writes_msg1_and_garbage_is_not_proof() {
        let (mut p, first) = ResetProbe::start(record("0123456789abcdef01"), 244).unwrap();
        assert!(!first.done && !first.frames.is_empty());
        let bad = batman_proto::frame::split(&[0u8; 48], 244).unwrap();
        let mut last = None;
        for f in bad {
            last = p.on_frame(f).or(last);
        }
        let s = last.expect("the probe ends");
        assert!(s.done && !s.proven);
    }
}
