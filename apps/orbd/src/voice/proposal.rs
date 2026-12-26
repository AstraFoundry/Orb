//! Strict provider JSON. The Go proposal decoder rejects duplicate keys.
//! A map with conflicting values must not turn into the last value silently,
//! including in a nested action or plugin arguments.
use anyhow::{Result, ensure};
use serde::{
    Deserialize, Deserializer,
    de::{Error, MapAccess, SeqAccess, Visitor},
};
use serde_json::{Map, Value};
use std::fmt;

struct Unique(Value);
impl<'de> Deserialize<'de> for Unique {
    fn deserialize<D: Deserializer<'de>>(d: D) -> std::result::Result<Self, D::Error> {
        d.deserialize_any(Decode).map(Self)
    }
}
struct Decode;
impl<'de> Visitor<'de> for Decode {
    type Value = Value;
    fn expecting(&self, f: &mut fmt::Formatter) -> fmt::Result {
        f.write_str("unambiguous JSON")
    }
    fn visit_bool<E: Error>(self, v: bool) -> std::result::Result<Value, E> {
        Ok(Value::Bool(v))
    }
    fn visit_i64<E: Error>(self, v: i64) -> std::result::Result<Value, E> {
        Ok(v.into())
    }
    fn visit_u64<E: Error>(self, v: u64) -> std::result::Result<Value, E> {
        Ok(v.into())
    }
    fn visit_f64<E: Error>(self, v: f64) -> std::result::Result<Value, E> {
        if !v.is_finite() {
            return Err(E::custom("nonfinite number"));
        }
        Ok(v.into())
    }
    fn visit_unit<E: Error>(self) -> std::result::Result<Value, E> {
        Ok(Value::Null)
    }
    fn visit_str<E: Error>(self, v: &str) -> std::result::Result<Value, E> {
        Ok(v.into())
    }
    fn visit_seq<A: SeqAccess<'de>>(self, mut seq: A) -> std::result::Result<Value, A::Error> {
        let mut values = Vec::new();
        while let Some(Unique(v)) = seq.next_element()? {
            values.push(v)
        }
        Ok(Value::Array(values))
    }
    fn visit_map<A: MapAccess<'de>>(self, mut map: A) -> std::result::Result<Value, A::Error> {
        let mut values = Map::new();
        while let Some(key) = map.next_key::<String>()? {
            if values.contains_key(&key) {
                return Err(A::Error::custom("duplicate JSON field"));
            }
            values.insert(key, map.next_value::<Unique>()?.0);
        }
        Ok(Value::Object(values))
    }
}
pub(super) fn decode(bytes: &[u8]) -> Result<Value> {
    serde_json::from_slice::<Unique>(bytes)
        .map(|v| v.0)
        .map_err(|_| anyhow::anyhow!("Invalid provider event"))
}
pub(super) fn arguments(text: &str) -> Result<Value> {
    ensure!(text.len() <= 128 * 1024, "Oversized tool proposal");
    let value = decode(text.as_bytes())?;
    ensure!(value.is_object(), "Tool arguments must be an object");
    Ok(value)
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn reject_ambiguous_nested_tool_arguments() {
        assert!(arguments(r#"{"action":{"op":"read","op":"write"}}"#).is_err());
        assert!(arguments(r#"{"action":"first","act\u0069on":"second"}"#).is_err());
        assert!(arguments(r#"[{"op":"read"}]"#).is_err());
        assert!(arguments(r#"{"data":[-10,0.25,2,true,false,null,"word"]}"#).is_ok());
    }
}
