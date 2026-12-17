# PER public provider on OCI Always Free

This deployment replaces the paid Cloudflare Container runtime with a self-managed Go provider on an Oracle Cloud Infrastructure (OCI) Always Free VM. It uses the existing PER native libp2p host, Amino DHT router, Bitswap engine, and Pebble-backed local block/DHT stores.

## Cost and limits

OCI documents Always Free compute resources that do not expire: up to 2 OCPUs and 12 GB RAM on Ampere A1, plus 200 GB combined boot/block volume storage in the tenancy's home region. This is sufficient for a modest PER test provider, not a promise of production SLA or unlimited capacity.

Important constraints:
- OCI account registration commonly requires a payment card for identity verification. Oracle states the card is not charged unless the account is upgraded.
- Always Free A1 capacity can be unavailable in the selected home region.
- OCI may reclaim idle Always Free compute instances under its published low-utilization policy.
- Keep every resource marked **Always Free Eligible** and do not upgrade to Pay As You Go.
- This repository does not create OCI resources, access an OCI account, or change billing.

Official references:
- https://docs.oracle.com/en-us/iaas/Content/FreeTier/freetier_topic-Always_Free_Resources.htm
- https://docs.oracle.com/en-us/iaas/Content/FreeTier/freetier.htm

## 1. Create the VM manually

In the OCI Console:
1. Select the tenancy's home region.
2. Create an Ubuntu ARM64 VM using `VM.Standard.A1.Flex`, within the Always Free allowance (start with 1 OCPU and 6 GB RAM; do not exceed 2 OCPUs / 12 GB total).
3. Use an Always Free Eligible boot volume; the default 50 GB is within the 200 GB combined allowance.
4. Assign a public IPv4 address.
5. In the VCN security list or network security group, allow inbound TCP 22 only from your administration IP, and TCP 80/443 from the Internet. Do not expose provider ports 8080 or 10000 publicly.
6. Create a DNS A record for the provider hostname pointing to the VM public IPv4 address.

Do not create paid load balancers, paid block volumes, paid gateways, or other resources outside the Always Free allowance.

## 2. Install Docker Engine and Compose

On the Ubuntu VM, install Docker Engine and the Docker Compose plugin using Docker's official Ubuntu instructions:
https://docs.docker.com/engine/install/ubuntu/

Clone this repository and check out the branch containing this deployment directory. From the repository root:

```sh
cp deploy/oci-always-free/.env.example deploy/oci-always-free/.env
```

Edit `deploy/oci-always-free/.env`:
- Set `PER_PROVIDER_PUBLIC_HOST` to the DNS name whose A record points to the VM.
- Generate `PER_PROVIDER_IDENTITY_SEED` once with `openssl rand -hex 32`. Keep it private and back it up securely. Changing it changes the libp2p PeerID.

Then start the provider:

```sh
docker compose --env-file deploy/oci-always-free/.env -f deploy/oci-always-free/docker-compose.yml up -d --build
```

The provider stores its Pebble block and DHT data in a named Docker volume. Caddy obtains and renews TLS certificates and proxies WSS traffic to the libp2p listener. Health and status requests are routed to the separate control listener.

## 3. Verify

```sh
curl -fsS https://YOUR_HOSTNAME/health
curl -fsS https://YOUR_HOSTNAME/status
docker compose --env-file deploy/oci-always-free/.env -f deploy/oci-always-free/docker-compose.yml logs --tail=100 per-provider
```

A healthy HTTP response alone does not prove public DHT publication. Acceptance requires:
1. A remote, independent libp2p node can connect to the advertised `/dns4/HOST/tcp/443/wss/p2p/PEER_ID` address.
2. The remote node discovers the synthetic probe CID through the public Amino DHT.
3. The remote node retrieves and verifies the block through Bitswap.
4. Restart the VM/provider and repeat the retrieval; PeerID and content CID must remain stable and the provider record must be re-announced.
5. Run the PER entity recovery tests separately. Bitswap retrieval alone is not proof of legitimate entity recovery or custody authority.

## Security and operational notes

- Keep SSH restricted to your administration IP.
- Never commit `.env`; it contains the provider identity seed.
- Keep OCI security rules limited to 22, 80, and 443. The internal control and libp2p ports are not published directly.
- Back up the named `per-data` volume and the identity seed independently.
- Monitor disk usage. This is a single-node provider, not a replicated archive or HA cluster.
- OCI Always Free is a zero-monthly-compute-cost option within quotas, not a contractual uptime guarantee.
