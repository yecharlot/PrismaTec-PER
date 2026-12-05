package per

import (
    "crypto/sha256"
    "encoding/hex"
    "encoding/json"
)

type Evidence struct {
    TransitionID string  `json:"transition_id"`
    RootCID RootCID `json:"root_cid"`
    ActorID string `json:"actor_id"`
    Capability string `json:"capability"`
    AuthorityHash string `json:"authority_hash"`
    NodeID NodeID `json:"node_id"`
    FromVersion uint64 `json:"from_version"`
    ToVersion uint64 `json:"to_version"`
    PreviousHash string `json:"previous_hash,omitempty"`
    StateHash string `json:"state_hash"`
    Hash string `json:"hash"`
    Custody *CustodyAcceptance `json:"custody,omitempty"`
    ContentManifestCID ContentManifestCID `json:"content_manifest_cid,omitempty"`
}

type Record struct {
    Identity Identity `json:"identity"`
    Snapshot Snapshot `json:"snapshot"`
    Authority authorityJSON `json:"authority"`
    AuthorityHash string `json:"authority_hash"`
    Genesis bool `json:"genesis,omitempty"`
    Evidence Evidence `json:"evidence"`
}

func stateHash(snapshot Snapshot) (string, error) {
    stateBytes, err := json.Marshal(snapshot.values)
    if err != nil { return "", err }
    digest := sha256.Sum256(stateBytes)
    return hex.EncodeToString(digest[:]), nil
}

func evidenceHash(evidence Evidence) (string, error) {
    evidence.Hash = ""
    canonical, err := json.Marshal(evidence)
    if err != nil { return "", err }
    digest := sha256.Sum256(canonical)
    return hex.EncodeToString(digest[:]), nil
}

func sha256Hex(data []byte) string {
    digest := sha256.Sum256(data)
    return hex.EncodeToString(digest[:])
}

func makeEvidence(root RootCID, request TransitionRequest, identity Identity, authorityHash string, from uint64, next Snapshot, previous string) (Evidence, error) {
    digest, err := stateHash(next)
    if err != nil { return Evidence{}, err }
    evidence := Evidence{
        TransitionID:request.ID, RootCID:root, ActorID:request.ActorID,
        Capability:request.Capability, AuthorityHash:authorityHash, NodeID:identity.NodeID,
        FromVersion:from, ToVersion:next.Version, PreviousHash:previous, StateHash:digest,
    }
    evidence.Hash, err = evidenceHash(evidence)
    return evidence, err
}

func makeGenesis(identity Identity, authority Authority, initial Snapshot, manifestCIDs ...ContentManifestCID) (Record, error) {
    authHash, err := authority.digest()
    if err != nil { return Record{}, err }
    stateDigest, err := stateHash(initial)
    if err != nil { return Record{}, err }
    var manifestCID ContentManifestCID
    if len(manifestCIDs) > 1 { return Record{}, ErrInvalidContentManifest }
    if len(manifestCIDs) == 1 {
        manifestCID = manifestCIDs[0]
        if manifestCID != initial.ContentManifestCID { return Record{}, ErrInvalidContentManifest }
    } else {
        manifestCID = initial.ContentManifestCID
    }
    evidence := Evidence{
        TransitionID:"GENESIS", RootCID:identity.RootCID, ActorID:authority.OwnerID,
        Capability:"entity.genesis", AuthorityHash:authHash, NodeID:identity.NodeID,
        FromVersion:0, ToVersion:0, StateHash:stateDigest, ContentManifestCID:manifestCID,
    }
    evidence.Hash, err = evidenceHash(evidence)
    if err != nil { return Record{}, err }
    return Record{Identity:identity, Snapshot:initial, Authority:authority.snapshot(), AuthorityHash:authHash, Genesis:true, Evidence:evidence}, nil
}
