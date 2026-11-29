import { useEffect, useRef } from "react";

import { actorAvatarURL } from "../../utils/format";
import { usePagedList } from "../../hooks/usePagedList";
import { Avatar, EmptyState, Spinner } from "../../ui/astryx";
import { Button } from "../../ui/button";
import { Input } from "../../ui/input";
import { Pagination } from "../../ui/pagination";
import { useActorIndex } from "../../views/actors/useActorIndex";

/** One page of actor rows; the index can carry several hundred. */
const PAGE_SIZE = 50;

/**
 * The aggregated actor index. Merged stage names are folded into their
 * canonical entry, whose count already includes the aliases — shown as a hint
 * so the user can see which names were merged.
 */
export function ActorIndexView({ onSelect }: { onSelect: (name: string) => void }) {
  const { actors, filtered: shown, keyword: filter, setKeyword: setFilter, loading, error, reload } =
    useActorIndex();
  const listKey = `mobile:actors:${filter}`;
  const paging = usePagedList({ total: shown.length, listKey, pageSize: PAGE_SIZE });
  const pageActors = shown.slice(paging.startIndex, paging.endIndex);
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const firstFilter = useRef(true);
  useEffect(() => {
    if (firstFilter.current) {
      firstFilter.current = false;
      return;
    }
    scrollRef.current?.scrollTo({ top: 0 });
  }, [filter]);
  const turnPage = (next: number) => {
    paging.goToPage(next);
    scrollRef.current?.scrollTo({ top: 0 });
  };

  if (loading) {
    return (
      <div className="flex items-center justify-center py-20">
        <Spinner size="lg" />
      </div>
    );
  }
  if (error) {
    return (
      <EmptyState
        actions={
          <Button onClick={reload} variant="default">
            重试
          </Button>
        }
        description={error}
        title="加载失败"
      />
    );
  }

  return (
    <div className="flex min-h-0 flex-1 flex-col px-4">
      <div className="py-2">
        <Input
          aria-label="筛选演员"
          onChange={(event) => setFilter(event.target.value)}
          placeholder="筛选演员"
          type="search"
          value={filter}
        />
      </div>
      <div className="pb-1 text-xs text-[var(--muted)]">{shown.length} 位演员</div>
      <div className="scroll-area min-h-0 flex-1 pb-4" data-scroll-key="main" ref={scrollRef}>
        {shown.length === 0 ? (
          <EmptyState title={actors.length === 0 ? "暂无演员数据" : "没有匹配的演员"} />
        ) : (
          <>
            {/* 画布 `演员 · 索引 · 移动 390×844`：2 列卡片（头像 / 名字 / 作品数 / 合并提示），
                不是整行列表——手机上一屏能扫到的人更多。 */}
            <ul className="m-0 grid list-none grid-cols-2 gap-2 p-0">
              {pageActors.map((actor) => {
                const src = actorAvatarURL(actor.profile);
                return (
                  <li key={actor.name}>
                    <Button
                      className="h-auto w-full flex-col items-center gap-2 rounded-[var(--radius)] border border-[var(--border)] bg-[var(--card)] px-3 py-4 text-center"
                      onClick={() => onSelect(actor.name)}
                      variant="ghost"
                    >
                      <Avatar name={actor.name} size="md" src={src || undefined} />
                      <span className="max-w-full truncate text-[13px] font-medium">{actor.name}</span>
                      <span className="text-[11px] leading-4 text-[var(--muted)] tabular-nums">
                        {actor.count} 部作品
                      </span>
                      {actor.aliases && actor.aliases.length > 0 ? (
                        <span className="max-w-full truncate text-[10px] leading-3 text-[var(--faint)]">
                          合并 +{actor.aliases.join("、")}
                        </span>
                      ) : null}
                    </Button>
                  </li>
                );
              })}
            </ul>
            <Pagination
              page={paging.page}
              pageCount={paging.pageCount}
              total={shown.length}
              unit="位"
              onPageChange={turnPage}
            />
          </>
        )}
      </div>
    </div>
  );
}
