//! Check file: starts from an empty shell history and no database under a fresh home directory, records two commands
//! the way the add subcommand does (ask the history whether to keep the command, then add it), and reads back the
//! most recent stored command. A fresh history must keep the first command it is given.

use std::fs;

use mcfly::settings::HistoryFormat;
use mcfly::history::History;

fn record(history: &History, command: &str) -> bool {
    let keep = history.should_add(command, None);
    if keep {
        history.add(command, "pd-session", "/", &Some(1_700_000_000), Some(0), &None);
    }
    keep
}

#[test]
fn a_fresh_history_keeps_its_first_commands() {
    let home = std::env::var("HOME").expect("HOME is set by the check");
    let histfile = format!("{home}/pd_empty_history");
    fs::write(&histfile, "").expect("write empty history file");
    // The test binary runs this single test, so no other thread reads the environment.
    unsafe {
        std::env::set_var("HISTFILE", &histfile);
    }

    let history = History::load(HistoryFormat::Bash);
    let first = record(&history, "echo first");
    let second = record(&history, "echo second");
    let last = history.last_command(&None).map(|c| c.cmd);
    println!("first kept: {first}, second kept: {second}, last stored: {last:?}");
    if last.as_deref() != Some("echo second") {
        panic!(
            "NOTHING RECORDED IN A FRESH HISTORY: first kept {first}, second kept {second}, last stored {last:?}"
        );
    }
}
