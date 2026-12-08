export interface User {
  id: string;
  name: string;
  email: string;
  createdAt: string;
}

export interface PollOption {
  id: string;
  text: string;
  votes: number;
}

export interface Poll {
  id: string;
  slug: string;
  question: string;
  options: PollOption[];
  allowMultiple: boolean;
  isActive: boolean;
  totalVotes: number;
  ownerId: string;
  ownerName: string;
  expiresAt?: string;
  createdAt: string;
}

export interface PollView extends Poll {
  isOwner: boolean;
  hasVoted: boolean;
  votedOptions?: string[];
  viewerCount: number;
}

export interface PollEvent {
  type: 'snapshot' | 'vote_update' | 'poll_status' | 'viewer_count';
  slug: string;
  counts?: Record<string, number>;
  totalVotes?: number;
  isActive?: boolean;
  viewerCount?: number;
  timestamp: string;
}

export interface AuthResponse {
  token: string;
  user: User;
}
