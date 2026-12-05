#!/usr/bin/env bash
set -euo pipefail

if [[ "${1:-}" == *.parquet || "${1:-}" == *.parq ]]; then
  echo "Parquet input detected. Parquet support requires the boldkit Go binary." >&2
  echo "Use: boldkit extract -input \"$1\"" >&2
  exit 1
fi

input_tsv="${1:-./BOLD_Public.*/BOLD_Public.*.tsv}"
output_tsv="${2:-taxonkit_input.tsv}"

if [[ "${input_tsv}" == *"*"* ]]; then
  mapfile -t matches < <(compgen -G "${input_tsv}")
  if (( ${#matches[@]} == 0 )); then
    echo "Input TSV not found: ${input_tsv}" >&2
    exit 1
  fi
  if (( ${#matches[@]} > 1 )); then
    echo "Input TSV glob matched multiple files; pass explicit path." >&2
    printf '  %s\n' "${matches[@]}" >&2
    exit 1
  fi
  input_tsv="${matches[0]}"
fi

if [[ -s "${output_tsv}" ]]; then
  echo "Output exists, skipping: ${output_tsv}" >&2
  exit 0
fi

if [[ ! -f "${input_tsv}" ]]; then
  echo "Input TSV not found: ${input_tsv}" >&2
  exit 1
fi

awk -F'\t' -v OFS="\t" '
NR==1{
  for(i=1;i<=NF;i++){
    if($i=="processid") pid=i;
    if($i=="bin_uri") bin=i;
    if($i=="kingdom") kingdom=i;
    if($i=="phylum") phylum=i;
    if($i=="class") class=i;
    if($i=="order") ord=i;
    if($i=="family") family=i;
    if($i=="subfamily") subfamily=i;
    if($i=="tribe") tribe=i;
    if($i=="genus") genus=i;
    if($i=="species") species=i;
  }
  if(!pid || !bin || !kingdom || !phylum || !class || !ord || !family || !genus || !species){
    print "Required headers missing in input TSV" > "/dev/stderr";
    exit 1;
  }
  if(!subfamily) subfamily=-1;
  if(!tribe) tribe=-1;
  print "kingdom","phylum","class","order","family","subfamily","tribe","genus","species","processid";
  next
}
{
  for(i=1;i<=NF;i++) if($i=="None" || $i=="NULL" || $i=="NA") $i="";

  pidv=$(pid);
  binv=$(bin);
  kingdomv=$(kingdom);
  phylumv=$(phylum);
  classv=$(class);
  ordv=$(ord);
  familyv=$(family);
  subfamilyv=(subfamily>0 ? $(subfamily) : "");
  tribev=(tribe>0 ? $(tribe) : "");
  genv=$(genus);
  specv=$(species);

  if(genv!="" && specv=="" && binv!=""){
    specv = genv " sp. " binv;
  }

  print kingdomv,phylumv,classv,ordv,familyv,subfamilyv,tribev,genv,specv,pidv
}
' "${input_tsv}" > "${output_tsv}"
