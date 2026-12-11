import { libp2pDefaults } from '@helia/libp2p'
import { multiaddr } from '@multiformats/multiaddr'
import { createHelia } from 'helia'
import { CID } from 'multiformats/cid'
import * as raw from 'multiformats/codecs/raw'
import { sha256 } from 'multiformats/hashes/sha2'

const encoder = new TextEncoder()

async function createNode () {
  const libp2p = libp2pDefaults()
  libp2p.addresses = { listen: ['/ip4/127.0.0.1/tcp/0'] }
  libp2p.peerDiscovery = []
  libp2p.connectionGater = {
    ...libp2p.connectionGater,
    denyDialMultiaddr: () => false
  }

  return await createHelia({ libp2p }).start()
}

async function provider () {
  const helia = await createNode()
  const content = encoder.encode('PrismaTec-PER native Bitswap <-> Helia interoperability')
  const digest = await sha256.digest(content)
  const cid = CID.createV1(raw.code, digest)
  await helia.blockstore.put(cid, content)

  const ready = {
    peer_id: helia.libp2p.peerId.toString(),
    addrs: helia.libp2p.getMultiaddrs().map(address => address.toString()),
    cid: cid.toString()
  }
  process.stdout.write('HELIA_READY ' + JSON.stringify(ready) + '\n')

  await new Promise(resolve => {
    process.stdin.setEncoding('utf8')
    process.stdin.once('data', resolve)
  })
  await helia.stop()
}

async function fetchBlock (address, cidString) {
  const helia = await createNode()
  try {
    await helia.libp2p.dial(multiaddr(address))
    const cid = CID.parse(cidString)
    const chunks = []
    for await (const chunk of helia.blockstore.get(cid, {
      signal: AbortSignal.timeout(25_000)
    })) {
      chunks.push(Buffer.from(chunk))
    }
    const content = Buffer.concat(chunks)
    process.stdout.write(JSON.stringify({
      cid: cid.toString(),
      hex: content.toString('hex')
    }) + '\n')
  } finally {
    await helia.stop()
  }
}

const [mode, ...args] = process.argv.slice(2)
if (mode === 'provider') {
  await provider()
} else if (mode === 'fetch' && args.length === 2) {
  await fetchBlock(args[0], args[1])
} else {
  throw new Error('usage: interop.mjs provider | fetch <multiaddr> <cid>')
}
