use std::env;
fn evaluate(effect: usize, count: usize) -> (i32, i32, i64) { match effect {
0 => { let statuses = [1]; let position = if count >= statuses.len() { 0 } else { count }; return (statuses[position], 0, 0); },
1 => { let statuses = [1]; let position = if count >= statuses.len() { 0 } else { count }; return (statuses[position], 1, 20); },
2 => { let statuses = [1]; let position = if count >= statuses.len() { 0 } else { count }; return (statuses[position], 0, 0); },
_ => (0, 0, 0), } }
fn main() { let args: Vec<String> = env::args().collect(); if args.len() != 3 { std::process::exit(2); }; let effect: usize = args[1].parse().unwrap(); let count: usize = args[2].parse().unwrap(); let (status, kind, value) = evaluate(effect, count); println!("{} {} {}", status, kind, value); }
