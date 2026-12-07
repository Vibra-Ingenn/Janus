/**
 * llama.h — ABI reference for janus/pkg/bridge (NOT compiled).
 *
 * Authoritative spec for purego bindings. Source tag: llama.cpp b13024.
 * When updating the engine pin, re-check offsets against scripts/dump_context_params
 * and pkg/bridge/llama_dl_linux.go (Linux by-value sizes).
 */

#pragma once
#include <stdint.h>
#include <stdbool.h>
#include <stddef.h>

#ifdef __cplusplus
extern "C" {
#endif

struct llama_model;
struct llama_context;
struct llama_sampler;

typedef int32_t llama_token;
typedef int32_t llama_pos;
typedef int32_t llama_seq_id;

typedef void (*llama_progress_callback)(float progress, void * user_data);

enum llama_split_mode {
    LLAMA_SPLIT_MODE_NONE  = 0,
    LLAMA_SPLIT_MODE_LAYER = 1,
    LLAMA_SPLIT_MODE_ROW   = 2,
};

enum llama_rope_scaling_type {
    LLAMA_ROPE_SCALING_TYPE_UNSPECIFIED = -1,
    LLAMA_ROPE_SCALING_TYPE_NONE        = 0,
    LLAMA_ROPE_SCALING_TYPE_LINEAR      = 1,
    LLAMA_ROPE_SCALING_TYPE_YARN        = 2,
};

enum llama_pooling_type {
    LLAMA_POOLING_TYPE_UNSPECIFIED = -1,
    LLAMA_POOLING_TYPE_NONE = 0,
    LLAMA_POOLING_TYPE_MEAN = 1,
    LLAMA_POOLING_TYPE_CLS  = 2,
    LLAMA_POOLING_TYPE_LAST = 3,
};

/* -------------------------------------------------------------------------
 * llama_model_params (b12973)
 *
 * Go mirror: bridge.LlamaModelParams (hand layout) + linuxModelParamsSize=80
 * for the by-value copy passed to llama_model_load_from_file on Linux.
 * ---------------------------------------------------------------------- */

struct llama_model_params {
    const struct ggml_backend_dev ** devices;
    const struct llama_model_tensor_buft_override * tensor_buft_overrides;
    int32_t   n_gpu_layers;
    enum llama_split_mode split_mode;
    int32_t   load_mode;   /* enum llama_load_mode */
    int32_t   lazy_mode;   /* enum llama_lazy_mode */
    int32_t   main_gpu;
    const float * tensor_split;
    llama_progress_callback progress_callback;
    void *    progress_callback_user_data;
    const struct llama_model_kv_override * kv_overrides;
    bool      vocab_only;
    bool      check_tensors;
    bool      use_extra_bufts;
    bool      no_host;
    bool      no_alloc;
    bool      load_mtp;
};

/* -------------------------------------------------------------------------
 * llama_context_params (b12973)
 *
 * Go mirror: bridge.LlamaContextParams (512-byte DLL buffer; named head fields)
 * Linux ABI: 176 bytes passed by value (linuxContextParamsSize).
 *
 * Offset  Field (stable head — see docs/CONTEXT_PARAMS_B12973.md)
 * 0       n_ctx
 * 4       n_batch
 * 8       n_ubatch
 * 12      n_seq_max
 * 16      n_rs_seq
 * 20      n_outputs_max
 * 24      n_outputs_max_per_seq
 * 28      n_threads
 * 32      n_threads_batch
 * 52      flash_attn_type (enum)
 * 104     type_k (ggml_type)
 * 108     type_v (ggml_type)
 * ---------------------------------------------------------------------- */

struct llama_context_params {
    uint32_t n_ctx;
    uint32_t n_batch;
    uint32_t n_ubatch;
    uint32_t n_seq_max;
    uint32_t n_rs_seq;
    uint32_t n_outputs_max;
    uint32_t n_outputs_max_per_seq;
    int32_t  n_threads;
    int32_t  n_threads_batch;
    /* ... enums, rope/yarn, callbacks, KV types through byte 175 ... */
};

/* -------------------------------------------------------------------------
 * llama_batch (b12973) — 56 bytes on 64-bit (no all_pos_* fields)
 *
 * Go mirror: bridge.LlamaBatch, linuxBatchSize = 56
 * ---------------------------------------------------------------------- */

struct llama_batch {
    int32_t          n_tokens;
    llama_token    * token;
    float          * embd;
    llama_pos      * pos;
    int32_t        * n_seq_id;
    llama_seq_id  ** seq_id;
    int8_t         * logits;
};

/* -------------------------------------------------------------------------
 * Core API — symbols registered in bridge.LlamaLib (b12973 names)
 * ---------------------------------------------------------------------- */

void llama_backend_init (void);
void llama_backend_free (void);

struct llama_model * llama_model_load_from_file (
    const char * path_model,
    struct llama_model_params params
);
void llama_model_free (struct llama_model * model);

struct llama_context * llama_init_from_model (
    struct llama_model          * model,
    struct llama_context_params   params
);
void llama_free (struct llama_context * ctx);

int32_t llama_tokenize (
    const struct llama_model * model,
    const char               * text,
    int32_t                    text_len,
    llama_token              * tokens,
    int32_t                    n_tokens_max,
    bool                       add_special,
    bool                       parse_special
);

int llama_decode (struct llama_context * ctx, struct llama_batch batch);

float * llama_get_logits      (struct llama_context * ctx);
float * llama_get_logits_ith  (struct llama_context * ctx, int32_t i);

int32_t llama_token_to_piece (
    const struct llama_model * model,
    llama_token                token,
    char                     * buf,
    int32_t                    length,
    int32_t                    lstrip,
    bool                       special
);

/* Vocab helpers (b12973) */
int32_t llama_vocab_n_tokens (const struct llama_vocab * vocab);
llama_token llama_vocab_eos (const struct llama_vocab * vocab);
llama_token llama_vocab_eot (const struct llama_vocab * vocab);

/* Memory / KV (b12973) */
typedef struct llama_memory * llama_memory_t;
llama_memory_t llama_get_memory (const struct llama_context * ctx);
void llama_memory_clear (llama_memory_t mem, bool data);

#ifdef __cplusplus
}
#endif