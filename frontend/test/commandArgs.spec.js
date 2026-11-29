import { describe, expect, it } from 'vitest';
import { parseCommandArgs } from '../src/utils/commandArgs.js';

describe('remote argument grouping without shell evaluation', () => {
  const cases = [
    ['go version', ['go', 'version']],
    ['go   env\tGOPATH', ['go', 'env', 'GOPATH']],
    ['go env "GOPATH"', ['go', 'env', 'GOPATH']],
    ["go build 'a b.go'", ['go', 'build', 'a b.go']],
    ['go build "a b.go"', ['go', 'build', 'a b.go']],
    ['go test ""', ['go', 'test', '']],
    ['go env pre"fix value"post', ['go', 'env', 'prefix valuepost']],
    [String.raw`go build C:\src\main.go`, ['go', 'build', String.raw`C:\src\main.go`]],
    [String.raw`go build "C:\Program Files\main.go"`, ['go', 'build', String.raw`C:\Program Files\main.go`]],
    [String.raw`go build \\server\share\main.go`, ['go', 'build', String.raw`\\server\share\main.go`]],
    [String.raw`go env "a\"b"`, ['go', 'env', 'a"b']],
    ['go env $HOME $(literal) *.go', ['go', 'env', '$HOME', '$(literal)', '*.go']],
    ['   ', []],
  ];
  for (const [input, expected] of cases) it(input || 'empty', () => expect(parseCommandArgs(input)).toEqual(expected));
  for (const input of ['go env "open', "go env 'open"]) it('rejects ' + input, () => expect(() => parseCommandArgs(input)).toThrow('Unclosed quote'));
});
