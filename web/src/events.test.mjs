import test from 'node:test'
import assert from 'node:assert/strict'
import {parseEvent} from './events.mjs'
test('only accepts a session snapshot',()=>{
 assert.equal(parseEvent('event: heartbeat\ndata: {}'),null)
 assert.equal(parseEvent('event: session\ndata: {}'),null)
 assert.equal(parseEvent('event: session\nid: 2\ndata: {"id":"a","version":2,"ui":[]}').version,2)
})
