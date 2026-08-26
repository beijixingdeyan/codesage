package extract

import (
	"testing"

	"github.com/codesage/codesage/internal/symtab"
)

func TestPython(t *testing.T) {
	src := `import os
from pathlib import Path

class Config:
    """Config doc."""
    timeout = 30

    def __init__(self, name):
        self.name = name

    def load(self):
        return Path(self.name)

def run(cfg: Config) -> None:
    value = 10
    if value == 10:
        return load_all()

async def load_all():
    pass
`
	res := mustExtract(t, "main.py", src)
	allNamed(t, res, "os", "pathlib", "Config", "timeout", "__init__", "load", "run", "load_all")
	cfg := findName(t, res, "Config")
	if cfg.Kind.String() != "class" {
		t.Errorf("Config kind: %+v", cfg)
	}
	tf := findName(t, res, "timeout")
	if tf.Kind.String() != "field" {
		t.Errorf("timeout must be a field (class scope): %+v", tf)
	}
	if findName(t, res, "load_all").Kind.String() != "func" {
		t.Error("load_all func")
	}
	// locals must not be indexed
	for _, bad := range []string{"value", "name"} {
		if hasName(res, bad) {
			t.Errorf("local %q must not be indexed", bad)
		}
	}
}

func TestJavaScript(t *testing.T) {
	src := `import React from "react";

export const VERSION = "1.0";

class Button extends React.Component {
  onClick() {
    if (ready()) {
      return 1;
    }
  }
  render() { return null; }
}

export function renderAll() {
  const items = [1, 2];
  const sum = items.reduce((a, b) => a + b, 0);
  return sum;
}

const handler = (ev) => ev;

if (global.x) {
  doSomething();
}
`
	res := mustExtract(t, "app.js", src)
	allNamed(t, res, "react", "VERSION", "Button", "onClick", "render", "renderAll", "handler")
	// control keywords must not be methods
	for _, bad := range []string{"if", "for", "switch", "return"} {
		if hasName(res, bad) {
			t.Errorf("control keyword %q indexed as symbol", bad)
		}
	}
	if findName(t, res, "handler").Kind.String() != "func" {
		t.Errorf("arrow function must be a func: %+v", findName(t, res, "handler"))
	}
	// locals are not functions
	for _, bad := range []string{"items", "sum", "ev", "a", "b"} {
		if hasName(res, bad) {
			t.Errorf("local %q indexed", bad)
		}
	}
}

func TestTypeScript(t *testing.T) {
	src := `export interface User { id: number }
export enum Role { Admin, User }
export type ID = string;
class Service<T> {
  async fetch(id: T): Promise<User> { return null as any; }
}
`
	res := mustExtract(t, "model.ts", src)
	allNamed(t, res, "User", "Role", "ID", "Service", "fetch")
	if findName(t, res, "User").Kind.String() != "interface" {
		t.Error("User interface")
	}
	if findName(t, res, "Role").Kind.String() != "enum" {
		t.Error("Role enum")
	}
}

func TestJava(t *testing.T) {
	src := `package com.example;
import java.util.List;

public class App {
    private int count = 3;

    public App() {}

    public void run(List<String> items) {
        int local = 4;
        System.out.println(local);
    }

    public static void main(String[] args) {}
}
`
	res := mustExtract(t, "App.java", src)
	allNamed(t, res, "com.example", "App", "count", "run", "main")
	if findName(t, res, "count").Kind.String() != "field" {
		t.Error("count field")
	}
	if hasName(res, "local") {
		t.Error("local must not be indexed")
	}
}

func TestJavaConstructor(t *testing.T) {
	src := `public class Svc {
    public Svc(int port) {}
    public void start() {}
}
`
	res := mustExtract(t, "Svc.java", src)
	var ctor *symtab.Symbol
	for i := range res.Symbols {
		s := &res.Symbols[i]
		if s.Name == "Svc" && s.Kind == symtab.KindMethod {
			ctor = s
		}
	}
	if ctor == nil {
		t.Fatalf("constructor must be a method named after the class: %v", names(res))
	}
	if ctor.Scope != "Svc" {
		t.Errorf("ctor scope: %+v", ctor)
	}
}

func TestC(t *testing.T) {
	src := `#include <stdio.h>
#define MAX 100

typedef struct Point {
    int x;
    int y;
} Point;

int add(int a, int b) { return a + b; }

static const int LIMIT = 5;
`
	res := mustExtract(t, "main.c", src)
	allNamed(t, res, "stdio.h", "MAX", "Point", "add", "LIMIT")
	if findName(t, res, "MAX").Kind.String() != "macro" {
		t.Error("MAX macro")
	}
	if findName(t, res, "Point").Kind.String() != "struct" {
		t.Error("Point struct")
	}
}

func TestCpp(t *testing.T) {
	src := `#include <vector>
namespace net {

class Socket {
public:
    void open();
    int port = 80;
};

void Socket::open() {}

struct Vec { float x; };

using IntList = std::vector<int>;

}
`
	res := mustExtract(t, "net.cpp", src)
	allNamed(t, res, "vector", "net", "Socket", "open", "port", "Vec", "IntList")
	open := findName(t, res, "open")
	if open.Kind.String() != "method" || open.Scope != "Socket" {
		t.Errorf("Socket::open: %+v", open)
	}
	if findName(t, res, "net").Kind.String() != "package" {
		t.Error("namespace → package")
	}
}

func TestCSharp(t *testing.T) {
	src := `using System;
using System.Collections.Generic;

namespace Acme {
    public class Widget {
        private int id;
        public Widget(int id) { this.id = id; }
        public string Render() { return id.ToString(); }
    }
}
`
	res := mustExtract(t, "Widget.cs", src)
	allNamed(t, res, "System", "System.Collections.Generic", "Acme", "Widget", "id", "Render")
	if findName(t, res, "Render").Kind.String() != "method" {
		t.Error("Render method")
	}
}

func TestRust(t *testing.T) {
	src := `use std::collections::HashMap;

pub const MAX: usize = 10;

pub struct Server {
    pub addr: String,
}

impl Server {
    pub fn start(&self) {}
}

pub fn main() {
    let x = 1;
}

macro_rules! vec2 {
    () => {};
}
`
	res := mustExtract(t, "main.rs", src)
	allNamed(t, res, "std", "MAX", "Server", "addr", "start", "main", "vec2")
	if hasName(res, "x") {
		t.Error("local must not be indexed")
	}
}

func TestRuby(t *testing.T) {
	src := `require 'json'

module Acme
  class Worker
    MAX_JOBS = 5

    def run(job)
      job.execute
    end
  end
end
`
	res := mustExtract(t, "worker.rb", src)
	allNamed(t, res, "json", "Acme", "Worker", "MAX_JOBS", "run")
	if findName(t, res, "Acme").Kind.String() != "package" {
		t.Error("module → package")
	}
	if findName(t, res, "run").Kind.String() != "method" || findName(t, res, "run").Scope != "Worker" {
		t.Errorf("run must be a Worker method: %+v", findName(t, res, "run"))
	}
}

func TestPHP(t *testing.T) {
	src := `<?php
namespace App;

use App\Models\User;

class HomeController {
    private $view;

    public function index() {
        $local = 1;
        return $local;
    }
}

function helper() {}
`
	res := mustExtract(t, "home.php", src)
	allNamed(t, res, "App", `App\Models\User`, "HomeController", "view", "index", "helper")
	if hasName(res, "local") {
		t.Error("local must not be indexed")
	}
}

func TestKotlin(t *testing.T) {
	src := `package com.acme

import kotlin.math.max

data class User(val id: Long, val name: String)

class Repo {
    val cache = 1
    fun find(id: Long): User? { return null }
}
`
	res := mustExtract(t, "repo.kt", src)
	allNamed(t, res, "com.acme", "User", "Repo", "cache", "find")
	if findName(t, res, "User").Kind.String() != "class" {
		t.Error("data class → class")
	}
	if findName(t, res, "cache").Kind.String() != "field" {
		t.Errorf("val inside class: %+v", findName(t, res, "cache"))
	}
}

func TestSwift(t *testing.T) {
	src := `import Foundation

struct Config {
    let timeout: Int
}

class AppDelegate {
    func applicationDidFinish() {}
}

extension Config {
    func isValid() -> Bool { return true }
}
`
	res := mustExtract(t, "app.swift", src)
	allNamed(t, res, "Config", "timeout", "AppDelegate", "applicationDidFinish", "isValid")
	if findName(t, res, "Config").Kind.String() != "struct" {
		t.Error("struct kind")
	}
	if findName(t, res, "isValid").Kind.String() != "method" {
		t.Error("extension method")
	}
}

func TestPythonRawStringAndComments(t *testing.T) {
	src := "# comment\n" +
		`def doc():
    """Triple
    quoted"""
    r"raw string x = 1"
    'single "quoted"'
    return 1
`
	res := mustExtract(t, "doc.py", src)
	allNamed(t, res, "doc")
	if len(res.Symbols) != 1 {
		t.Errorf("strings inside must not create symbols: %v", names(res))
	}
}

func TestCppClassForwardDeclaration(t *testing.T) {
	src := `class Widget;
class Button { public: void click(); };
`
	res := mustExtract(t, "fwd.hpp", src)
	if hasName(res, "Widget") {
		t.Errorf("forward declaration must not be a class: %v", names(res))
	}
	if !hasName(res, "Button") {
		t.Error("real class must be indexed")
	}
}

func TestParseScript(t *testing.T) {
	// all specs must compile — already done via init; sanity check one more
	for _, c := range []struct{ path, src string }{
		{"a.py", "def f():\n    pass\n"},
		{"a.js", "function f(){}\n"},
		{"a.rb", "def f\nend\n"},
		{"a.php", "<?php function f() {}\n"},
		{"a.kt", "fun f() {}\n"},
		{"a.swift", "func f() {}\n"},
		{"a.rs", "fn f() {}\n"},
		{"a.cs", "class A { void M() {} }\n"},
		{"a.c", "int f(void) { return 0; }\n"},
		{"a.cpp", "int f() { return 0; }\n"},
		{"a.java", "class A { void m() {} }\n"},
	} {
		r, err := NewRegistry().ExtractOne(c.path, []byte(c.src))
		if err != nil {
			t.Errorf("%s: %v", c.path, err)
			continue
		}
		if r != nil && len(r.Symbols) == 0 {
			t.Errorf("%s: no symbols in %q", c.path, c.src)
		}
	}
}
